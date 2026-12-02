package finetunescript

import (
	"fmt"
	"strings"
)

// Config defines parameters for generating a real PyTorch + Transformers + PEFT /
// Diffusers fine-tuning Python script that runs on Modal, Google Colab, Kaggle, or RunPod.
type Config struct {
	JobID               string
	FineTunedModel      string
	BaseModel           string // HF repo ID, HF repo/subfile, direct URL, or filename when BaseModelURL is provided
	BaseModelURL        string // Optional authenticated server download URL for locally uploaded base weights
	ModelSource         string // huggingface | url | upload
	DatasetURL          string // Authenticated server download URL for training dataset
	DatasetName         string
	TaskType            string // text | image | audio | vision
	Method              string // lora | qlora | sft | dpo | dreambooth | textual_inversion | full
	Quantization        string // NF4 | FP4 | INT8 | Q2_K | Q4_K_M | Q4_L | Q4_0 | Q8_0 | etc. (used when Method == "qlora")
	Epochs              int
	Accelerator         string
	CallbackURL         string // POST JSON status/progress/log_line updates
	CheckpointURL       string // Legacy single-shot checkpoint URL (fallback)
	UploadChunkURL      string // POST raw 16 MB streaming chunks (supports 2 TB+ through Cloudflare/Nginx)
	ResumeCheckpointURL string // GET checkpoint_latest.zip when resuming after provider interruption
	ArtifactURL         string // Legacy single-shot artifact URL (fallback)
	CallbackToken       string
	HFToken             string
	OutputZipPath       string // Local path where output.zip is saved (default: "output.zip")
}

func pyStr(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	s = strings.ReplaceAll(s, "\r", "")
	return `"` + s + `"`
}

// Generate produces a complete, self-contained Python script that performs REAL
// gradient-based fine-tuning with PyTorch + Transformers + PEFT (or Diffusers for
// image tasks), continuously saves & uploads resumable checkpoints via 16 MB
// streaming chunks (capable of multi-TB uploads without 413 errors or RAM bloat),
// writes trained weights + checkpoints + training_details.json + training.log
// into output.zip, streams progress callbacks, and uploads the ZIP.
func Generate(cfg Config) string {
	epochs := cfg.Epochs
	if epochs < 1 {
		epochs = 3
	}
	task := strings.ToLower(strings.TrimSpace(cfg.TaskType))
	if task == "" {
		task = "text"
	}
	method := strings.ToLower(strings.TrimSpace(cfg.Method))
	if method == "" {
		method = "lora"
	}
	quantization := strings.ToUpper(strings.TrimSpace(cfg.Quantization))
	if method == "qlora" && quantization == "" {
		quantization = "NF4"
	}
	outZip := strings.TrimSpace(cfg.OutputZipPath)
	if outZip == "" {
		outZip = "output.zip"
	}

	return fmt.Sprintf(`#!/usr/bin/env python3
"""Real Fine-Tuning Worker Script (PyTorch + Transformers + PEFT / Diffusers) with 16MB chunked 2TB+ uploads, QLoRA bit-width profiles, auto post-training eval & resume."""
import csv
import gc
import io
import json
import math
import os
import shutil
import subprocess
import sys
import time
import traceback
import urllib.error
import urllib.parse
import urllib.request
import uuid
import zipfile
from pathlib import Path

os.environ["TQDM_DISABLE"] = "1"
os.environ["HF_HUB_DISABLE_PROGRESS_BARS"] = "1"
os.environ["TOKENIZERS_PARALLELISM"] = "false"
os.environ.setdefault("PYTORCH_CUDA_ALLOC_CONF", "expandable_segments:True")

JOB_ID = %s
FINE_TUNED_MODEL = %s
BASE_MODEL = %s
BASE_MODEL_URL = %s
MODEL_SOURCE = %s
DATASET_URL = %s
DATASET_NAME = %s
TASK_TYPE = %s
METHOD = %s
QUANTIZATION = %s
EPOCHS = %d
ACCELERATOR = %s
CALLBACK_URL = %s
CHECKPOINT_URL = %s
UPLOAD_CHUNK_URL = %s
RESUME_CHECKPOINT_URL = %s
ARTIFACT_URL = %s
CALLBACK_TOKEN = %s
HF_TOKEN = %s
OUTPUT_ZIP_PATH = %s

CHUNK_BYTES = 16 * 1024 * 1024  # 16 MB chunks: bypasses Cloudflare/Nginx 100MB caps & handles 2TB+ with constant RAM
WORK_DIR = Path("ft_work_" + JOB_ID)
WORK_DIR.mkdir(parents=True, exist_ok=True)
LOG_FILE = WORK_DIR / "training.log"
CHECKPOINTS_DIR = WORK_DIR / "checkpoints"
CHECKPOINTS_DIR.mkdir(parents=True, exist_ok=True)
OUTPUT_DIR = WORK_DIR / "model_out"
OUTPUT_DIR.mkdir(parents=True, exist_ok=True)
LATEST_CKPT_ZIP = Path("checkpoint_latest.zip")
LATEST_CKPT_META = Path("checkpoint_meta.json")


def split_hf_repo_and_file(ref):
    """Split 'owner/repo/path/file.safetensors' -> ('owner/repo', 'path/file.safetensors')."""
    s = str(ref or "").strip()
    if not s or os.path.exists(s) or s.startswith(("http://", "https://", "/", ".")):
        return s, ""
    parts = [p for p in s.split("/") if p]
    if len(parts) >= 3:
        return f"{parts[0]}/{parts[1]}", "/".join(parts[2:])
    return s, ""


def _post_callback(payload):
    if not CALLBACK_URL:
        return
    try:
        body = json.dumps({**payload, "token": CALLBACK_TOKEN}).encode("utf-8")
        req = urllib.request.Request(
            CALLBACK_URL,
            data=body,
            headers={
                "Content-Type": "application/json",
                "Authorization": f"Bearer {CALLBACK_TOKEN}",
            },
            method="POST",
        )
        with urllib.request.urlopen(req, timeout=15) as resp:
            resp.read()
    except Exception:
        pass


def log(stage, msg, progress=None, trained_tokens=None):
    ts = time.strftime("%%H:%%M:%%S", time.gmtime())
    line = f"{ts} [{stage}] {msg}"
    print(line, flush=True)
    try:
        with open(LOG_FILE, "a", encoding="utf-8") as lf:
            lf.write(line + "\n")
    except Exception:
        pass
    payload = {"status": "running", "log_line": line}
    if progress is not None:
        payload["progress"] = int(progress)
    if trained_tokens is not None:
        payload["trained_tokens"] = int(trained_tokens)
    _post_callback(payload)


def ensure_packages():
    needed = ["transformers", "peft", "accelerate", "safetensors", "datasets", "huggingface_hub"]
    if METHOD == "qlora":
        needed.append("bitsandbytes")
    if DATASET_NAME.lower().endswith(".parquet"):
        needed.extend(["pyarrow", "pandas"])
    if TASK_TYPE == "image":
        needed.extend(["diffusers", "Pillow"])
    elif TASK_TYPE == "audio":
        needed.extend(["librosa", "soundfile"])
    elif TASK_TYPE == "vision":
        needed.append("Pillow")

    missing = []
    import_names = {"Pillow": "PIL", "huggingface_hub": "huggingface_hub"}
    for pkg in needed:
        mod = import_names.get(pkg, pkg)
        try:
            __import__(mod)
        except ImportError:
            missing.append(pkg)

    if missing:
        log("deps", f"Installing required ML packages: {', '.join(missing)}", progress=4)
        cmd = [sys.executable, "-m", "pip", "install", "-q", "--upgrade"] + missing
        res = subprocess.run(cmd, capture_output=True, text=True)
        if res.returncode != 0:
            raise RuntimeError(f"pip install failed ({', '.join(missing)}): {res.stderr[-600:]}")

    # Colab images often ship an old torchao that the installed transformers/peft
    # refuses to load ("only versions above 0.16.0 are supported"). Upgrade it
    # before importing torch so the environment is valid.
    try:
        from importlib.metadata import PackageNotFoundError, version
        try:
            torchao_version = version("torchao")
        except PackageNotFoundError:
            torchao_version = ""
        if torchao_version:
            parts = torchao_version.split(".")
            major = int(parts[0]) if parts and parts[0].isdigit() else 0
            minor = int(parts[1]) if len(parts) > 1 and parts[1].isdigit() else 0
            if major == 0 and minor < 16:
                log("deps", f"Upgrading incompatible torchao {torchao_version} to >=0.16.0", progress=5)
                res = subprocess.run(
                    [sys.executable, "-m", "pip", "install", "-q", "--upgrade", "torchao>=0.16.0"],
                    capture_output=True,
                    text=True,
                )
                if res.returncode != 0:
                    raise RuntimeError(f"torchao upgrade failed: {res.stderr[-600:]}")
    except RuntimeError:
        raise
    except Exception:
        pass
    try:
        import torch
        dev = torch.cuda.get_device_name(0) if torch.cuda.is_available() else "CPU"
        log("env", f"PyTorch {torch.__version__} ready | device={dev} | gpus={torch.cuda.device_count()}", progress=8)
    except Exception as e:
        raise RuntimeError(f"PyTorch unavailable: {e}")


_HEARTBEAT_STOP = None


def _start_heartbeat_thread():
    import threading
    global _HEARTBEAT_STOP
    stop_ev = threading.Event()
    _HEARTBEAT_STOP = stop_ev

    def _run():
        while not stop_ev.wait(25.0):
            try:
                _post_callback({"status": "running"})
            except Exception:
                pass

    t = threading.Thread(target=_run, daemon=True)
    t.start()
    return stop_ev


def download_file(url, dst_path, label, allow_404=False):
    if not url:
        return None
    log("download", f"Downloading {label}...")
    headers = {"User-Agent": "new-api-finetune-worker/1.0"}
    if CALLBACK_TOKEN and ("/deployments/fine_tuning/" in url):
        headers["Authorization"] = f"Bearer {CALLBACK_TOKEN}"
    elif HF_TOKEN and "huggingface.co" in url:
        headers["Authorization"] = f"Bearer {HF_TOKEN}"
    req = urllib.request.Request(url, headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=600) as resp, open(dst_path, "wb") as out:
            total = 0
            while True:
                chunk = resp.read(1024 * 1024)
                if not chunk:
                    break
                out.write(chunk)
                total += len(chunk)
        log("download", f"Downloaded {label} ({total / (1024 * 1024):.2f} MB)")
        return dst_path
    except urllib.error.HTTPError as he:
        if allow_404 and he.code == 404:
            return None
        raise


def _zip_compression_for(file_path):
    """Store already high-entropy binary weights uncompressed (ZIP_STORED) for 30x faster packaging."""
    low = str(file_path).lower()
    if low.endswith((".safetensors", ".bin", ".pt", ".pth", ".ckpt", ".zip", ".gz", ".png", ".jpg", ".webp")):
        return zipfile.ZIP_STORED
    return zipfile.ZIP_DEFLATED


def _upload_chunked(kind, file_path, extra_params=None, log_progress=False):
    """Stream any size file (up to 2 TB+) in 16 MB raw binary chunks with per-chunk retries."""
    if not UPLOAD_CHUNK_URL or not os.path.exists(file_path):
        return False
    total_size = os.path.getsize(file_path)
    if total_size <= 0:
        return False

    upload_id = uuid.uuid4().hex[:12]
    sep = "&" if "?" in UPLOAD_CHUNK_URL else "?"
    offset = 0
    last_logged_bucket = 0

    with open(file_path, "rb") as f:
        while offset < total_size:
            chunk = f.read(CHUNK_BYTES)
            if not chunk:
                break
            is_final = (offset + len(chunk)) >= total_size
            params = {
                "kind": kind,
                "upload_id": upload_id,
                "offset": str(offset),
                "total_size": str(total_size),
                "final": "1" if is_final else "0",
            }
            if is_final and extra_params:
                for k, v in extra_params.items():
                    params[k] = str(v)

            target_url = UPLOAD_CHUNK_URL + sep + urllib.parse.urlencode(params)
            last_err = None
            for attempt in range(6):
                try:
                    req = urllib.request.Request(
                        target_url,
                        data=chunk,
                        headers={
                            "Content-Type": "application/octet-stream",
                            "Content-Length": str(len(chunk)),
                            "Authorization": f"Bearer {CALLBACK_TOKEN}",
                        },
                        method="POST",
                    )
                    with urllib.request.urlopen(req, timeout=180) as resp:
                        resp.read()
                    last_err = None
                    break
                except Exception as exc:
                    last_err = exc
                    time.sleep(min(20, 2 * (attempt + 1)))
            if last_err is not None:
                raise last_err

            offset += len(chunk)
            if log_progress and total_size >= 64 * 1024 * 1024:
                pct_done = int((offset * 100) / total_size)
                bucket = (pct_done // 25) * 25
                if bucket >= 25 and bucket > last_logged_bucket and bucket < 100:
                    last_logged_bucket = bucket
                    log("upload", f"Uploaded {offset / (1024 * 1024):.1f} / {total_size / (1024 * 1024):.1f} MB ({bucket}%%)", progress=98)
    return True


def restore_resume_checkpoint():
    """Locate and extract any saved resume checkpoint (from env, local runtime, or server URL)."""
    resume_zip = None
    env_ck = os.environ.get("FT_LOCAL_RESUME_CHECKPOINT", "").strip()
    if env_ck and os.path.exists(env_ck) and os.path.getsize(env_ck) > 0:
        resume_zip = Path(env_ck)
    elif Path("resume_checkpoint.zip").exists() and Path("resume_checkpoint.zip").stat().st_size > 0:
        resume_zip = Path("resume_checkpoint.zip")
    elif RESUME_CHECKPOINT_URL:
        dl_dst = WORK_DIR / "resume_checkpoint.zip"
        try:
            got = download_file(RESUME_CHECKPOINT_URL, dl_dst, "latest saved checkpoint", allow_404=True)
            if got and os.path.exists(got) and os.path.getsize(got) > 0:
                resume_zip = Path(got)
        except Exception as exc:
            log("resume", f"No remote checkpoint retrieved ({exc}); starting fresh")

    if not resume_zip:
        return None

    extract_dir = WORK_DIR / "resumed_ckpt"
    if extract_dir.exists():
        shutil.rmtree(extract_dir, ignore_errors=True)
    extract_dir.mkdir(parents=True, exist_ok=True)
    try:
        with zipfile.ZipFile(resume_zip, "r") as zf:
            zf.extractall(extract_dir)
        state_file = extract_dir / "checkpoint_state.json"
        if not state_file.exists():
            return None
        state = json.loads(state_file.read_text(encoding="utf-8"))
        state["_dir"] = str(extract_dir)
        log(
            "resume",
            f"Restored saved checkpoint: completed_epoch={state.get('completed_epoch', 0)}, global_step={state.get('global_step', 0)}, trained_tokens={state.get('trained_tokens', 0):,}",
            progress=max(12, int(state.get("progress", 15))),
            trained_tokens=int(state.get("trained_tokens", 0)),
        )
        return state
    except Exception as exc:
        log("resume", f"Could not restore checkpoint archive ({exc}); starting fresh")
        return None


def save_and_upload_checkpoint(model, optimizer, completed_epoch, current_epoch, global_step, trained_tokens, loss_history, progress, is_epoch_end=False, scheduler=None):
    """Persist resumable weights + optimizer/scheduler state + progress into checkpoint_latest.zip and stream-sync in 16MB chunks."""
    import torch

    stage_dir = WORK_DIR / "ckpt_staging"
    if stage_dir.exists():
        shutil.rmtree(stage_dir, ignore_errors=True)
    model_dir = stage_dir / "checkpoint_model"
    model_dir.mkdir(parents=True, exist_ok=True)

    model.save_pretrained(str(model_dir), safe_serialization=True)
    try:
        torch.save(optimizer.state_dict(), str(stage_dir / "optimizer.pt"))
    except Exception:
        pass
    if scheduler is not None:
        try:
            torch.save(scheduler.state_dict(), str(stage_dir / "scheduler.pt"))
        except Exception:
            pass

    state = {
        "job_id": JOB_ID,
        "completed_epoch": int(completed_epoch),
        "current_epoch": int(current_epoch),
        "global_step": int(global_step),
        "trained_tokens": int(trained_tokens),
        "loss_history": loss_history,
        "progress": int(progress),
        "saved_at": int(time.time()),
    }
    (stage_dir / "checkpoint_state.json").write_text(json.dumps(state, indent=2), encoding="utf-8")

    tmp_zip = Path(str(LATEST_CKPT_ZIP) + ".tmp")
    with zipfile.ZipFile(tmp_zip, "w", allowZip64=True) as zf:
        for f in stage_dir.rglob("*"):
            if f.is_file():
                zf.write(f, arcname=str(f.relative_to(stage_dir)).replace("\\", "/"), compress_type=_zip_compression_for(f))
        if LOG_FILE.exists():
            zf.write(LOG_FILE, arcname="training.log", compress_type=zipfile.ZIP_DEFLATED)
    os.replace(tmp_zip, LATEST_CKPT_ZIP)

    if is_epoch_end and completed_epoch > 0:
        ep_dir = CHECKPOINTS_DIR / f"checkpoint-epoch-{completed_epoch}"
        if ep_dir.exists():
            shutil.rmtree(ep_dir, ignore_errors=True)
        shutil.copytree(model_dir, ep_dir)
        (ep_dir / "trainer_state.json").write_text(json.dumps(state, indent=2), encoding="utf-8")

    size_bytes = os.path.getsize(LATEST_CKPT_ZIP)
    state["size_bytes"] = size_bytes
    uploaded = False
    if UPLOAD_CHUNK_URL:
        try:
            uploaded = _upload_chunked(
                "checkpoint",
                str(LATEST_CKPT_ZIP),
                {
                    "epoch": completed_epoch,
                    "step": global_step,
                    "trained_tokens": trained_tokens,
                    "progress": progress,
                },
                log_progress=False,
            )
        except Exception as exc:
            log("checkpoint", f"Checkpoint saved locally (remote sync deferred: {exc})")
    state["uploaded"] = uploaded
    LATEST_CKPT_META.write_text(json.dumps(state), encoding="utf-8")

    size_mb = size_bytes / (1024 * 1024)
    sync_tag = "synced to server" if uploaded else "staged locally"
    log(
        "checkpoint",
        f"Saved resumable checkpoint (epoch={current_epoch}/{EPOCHS}, step={global_step}, {size_mb:.2f} MB, {sync_tag})",
        progress=progress,
        trained_tokens=trained_tokens,
    )


def format_openai_messages(messages):
    parts = []
    for m in messages:
        if not isinstance(m, dict):
            continue
        role = str(m.get("role", "user")).strip().lower()
        content = m.get("content", "")
        if isinstance(content, list):
            content = " ".join(
                str(p.get("text", "")) for p in content if isinstance(p, dict) and p.get("type") == "text"
            )
        elif content is None:
            content = ""
        if not content and m.get("tool_calls"):
            content = json.dumps(m["tool_calls"], ensure_ascii=False)
        parts.append(f"<|{role}|>\n{content}")
    return "\n".join(parts)


def _iter_openai_records(dataset_path):
    """Yield (row_num, record_dict) from .jsonl, .json, .parquet, or .csv OpenAI-compatible files."""
    low = str(dataset_path).lower()
    if low.endswith(".parquet"):
        import pandas as pd
        df = pd.read_parquet(dataset_path)
        for idx, row in enumerate(df.to_dict(orient="records"), start=1):
            rec = {}
            for k, v in row.items():
                if hasattr(v, "tolist"):
                    v = v.tolist()
                if isinstance(v, str) and k in ("messages", "input", "preferred_output", "non_preferred_output"):
                    try:
                        v = json.loads(v)
                    except Exception:
                        pass
                rec[k] = v
            yield idx, rec
        return
    if low.endswith(".json"):
        data = json.loads(Path(dataset_path).read_text(encoding="utf-8-sig"))
        if not isinstance(data, list):
            raise RuntimeError("JSON dataset must be a top-level array of OpenAI records")
        for idx, obj in enumerate(data, start=1):
            yield idx, obj
        return
    if low.endswith(".csv"):
        import csv
        with open(dataset_path, "r", encoding="utf-8-sig", newline="") as f:
            reader = csv.DictReader(f)
            for idx, row in enumerate(reader, start=2):
                raw_msgs = (row.get("messages") or "").strip()
                if not raw_msgs:
                    continue
                yield idx, {"messages": json.loads(raw_msgs)}
        return
    with open(dataset_path, "r", encoding="utf-8-sig", errors="strict") as f:
        for line_num, raw_line in enumerate(f, start=1):
            line = raw_line.strip()
            if not line:
                continue
            yield line_num, json.loads(line)


def load_openai_jsonl_samples(dataset_path):
    """Strictly parse OpenAI fine-tuning datasets (.jsonl/.json/.parquet/.csv) and collect up to 3 eval pairs."""
    texts = []
    eval_pairs = []
    seen_prompts = set()
    for line_num, obj in _iter_openai_records(dataset_path):
        if not isinstance(obj, dict):
            raise RuntimeError(f"Row {line_num}: expected object in OpenAI fine-tuning format")
        if METHOD == "dpo":
            inp = obj.get("input") or {}
            pref = obj.get("preferred_output") or []
            if not isinstance(inp, dict) or not isinstance(inp.get("messages"), list) or not isinstance(pref, list) or not pref:
                raise RuntimeError(f"Row {line_num}: invalid OpenAI DPO record")
            full_msgs = inp["messages"] + pref
            texts.append(format_openai_messages(full_msgs))
            if len(eval_pairs) < 3:
                p_txt = format_openai_messages(inp["messages"])
                exp = str(pref[0].get("content", "") if isinstance(pref[0], dict) else "").strip()
                if p_txt and exp and p_txt not in seen_prompts:
                    seen_prompts.add(p_txt)
                    eval_pairs.append({"messages": inp["messages"], "expected": exp})
        else:
            msgs = obj.get("messages")
            if not isinstance(msgs, list) or len(msgs) < 2:
                raise RuntimeError(f"Row {line_num}: missing valid OpenAI 'messages' array")
            texts.append(format_openai_messages(msgs))
            if len(eval_pairs) < 3:
                last_asst = -1
                for idx in range(len(msgs) - 1, -1, -1):
                    if isinstance(msgs[idx], dict) and str(msgs[idx].get("role", "")).strip().lower() == "assistant":
                        last_asst = idx
                        break
                if last_asst > 0:
                    prompt_msgs = msgs[:last_asst]
                    exp_raw = msgs[last_asst].get("content", "")
                    if isinstance(exp_raw, list):
                        exp_raw = " ".join(str(p.get("text", "")) for p in exp_raw if isinstance(p, dict) and p.get("type") == "text")
                    exp = str(exp_raw or "").strip()
                    p_key = format_openai_messages(prompt_msgs)
                    if p_key and exp and p_key not in seen_prompts:
                        seen_prompts.add(p_key)
                        eval_pairs.append({"messages": prompt_msgs, "expected": exp})
    texts = [t for t in texts if t and t.strip()]
    if not texts:
        raise RuntimeError("Dataset contains no usable OpenAI training examples")
    return texts, eval_pairs


def _build_eval_summary(loss_history, eval_samples=None):
    initial_loss = round(float(loss_history[0]["loss"]), 6) if loss_history else 0.0
    final_loss = round(float(loss_history[-1]["loss"]), 6) if loss_history else 0.0
    reduction_pct = 0.0
    if initial_loss > 0 and final_loss >= 0:
        reduction_pct = round(((initial_loss - final_loss) / initial_loss) * 100.0, 2)
    samples_list = eval_samples or []
    avg_lat = round(sum(s.get("latency_ms", 0) for s in samples_list) / max(1, len(samples_list)), 1) if samples_list else 0.0
    avg_sim = round(sum(s.get("similarity_pct", 0) for s in samples_list) / max(1, len(samples_list)), 1) if samples_list else 0.0
    return {
        "tested_at": int(time.time()),
        "task_type": TASK_TYPE,
        "method": METHOD,
        "quantization": QUANTIZATION,
        "initial_loss": initial_loss,
        "final_loss": final_loss,
        "loss_reduction_pct": reduction_pct,
        "loss_history": loss_history,
        "avg_latency_ms": avg_lat,
        "avg_similarity_pct": avg_sim,
        "samples": samples_list,
    }


def _token_overlap_pct(expected_text, actual_text):
    exp_toks = [w for w in expected_text.lower().split() if w]
    act_toks = [w for w in actual_text.lower().split() if w]
    if not exp_toks or not act_toks:
        return 0.0
    exp_set = set(exp_toks)
    act_set = set(act_toks)
    inter = len(exp_set & act_set)
    if inter == 0:
        return 0.0
    prec = inter / len(act_set)
    rec = inter / len(exp_set)
    return round((2.0 * prec * rec / (prec + rec)) * 100.0, 1)


def run_post_training_eval(model, tokenizer, eval_pairs, device):
    """Run automatic post-training self-evaluation on sampled dataset prompts while weights are in VRAM."""
    import torch

    if not eval_pairs:
        return []
    log("eval", f"Running automatic post-training self-test on {len(eval_pairs)} dataset prompt(s)...", progress=92)
    prev_cache = getattr(model.config, "use_cache", False)
    model.config.use_cache = True
    model.eval()
    results = []
    try:
        for idx, pair in enumerate(eval_pairs, start=1):
            prompt_msgs = pair["messages"]
            expected = pair["expected"]
            prompt_display = ""
            for m in reversed(prompt_msgs):
                if isinstance(m, dict) and str(m.get("role", "")).lower() == "user":
                    c = m.get("content", "")
                    if isinstance(c, list):
                        c = " ".join(str(p.get("text", "")) for p in c if isinstance(p, dict) and p.get("type") == "text")
                    prompt_display = str(c or "").strip()
                    break
            if not prompt_display:
                prompt_display = format_openai_messages(prompt_msgs)

            prompt_text = format_openai_messages(prompt_msgs) + "\n<|assistant|>\n"
            t0 = time.time()
            try:
                enc = tokenizer(prompt_text, return_tensors="pt", truncation=True, max_length=384)
                enc = {k: v.to(device) for k, v in enc.items()}
                with torch.inference_mode():
                    out_ids = model.generate(
                        **enc,
                        max_new_tokens=140,
                        do_sample=False,
                        use_cache=True,
                        pad_token_id=tokenizer.pad_token_id or tokenizer.eos_token_id,
                    )
                in_len = int(enc["input_ids"].shape[-1])
                gen_text = tokenizer.decode(out_ids[0][in_len:], skip_special_tokens=True).strip()
                # Stop at any next synthetic role turn marker if emitted
                for marker in ("<|user|>", "<|system|>", "<|assistant|>"):
                    if marker in gen_text:
                        gen_text = gen_text.split(marker, 1)[0].strip()
                lat_ms = int((time.time() - t0) * 1000)
                sim_pct = _token_overlap_pct(expected, gen_text)
                results.append({
                    "prompt": prompt_display[:400],
                    "expected": expected[:500],
                    "output": gen_text[:600],
                    "latency_ms": lat_ms,
                    "similarity_pct": sim_pct,
                })
                log("eval", f"Auto-test #{idx}/{len(eval_pairs)}: {lat_ms}ms | token-overlap={sim_pct:.1f}%%")
            except Exception as ev_exc:
                log("eval", f"Auto-test #{idx} skipped: {ev_exc}")
    finally:
        model.config.use_cache = prev_cache
    return results


def _build_qlora_bnb_config(dtype):
    from transformers import BitsAndBytesConfig

    q = str(QUANTIZATION or "NF4").upper().strip()
    if q in ("INT8", "Q8_0", "Q8_K_XL"):
        log("model", f"Configuring QLoRA 8-bit quantization (profile={q}, BitsAndBytes LLM.int8)")
        return BitsAndBytesConfig(load_in_8bit=True)
    if q in ("FP4", "Q4_0", "Q4_1"):
        double_q = q != "Q4_0"
        log("model", f"Configuring QLoRA 4-bit FP4 quantization (profile={q}, double_quant={double_q})")
        return BitsAndBytesConfig(
            load_in_4bit=True,
            bnb_4bit_quant_type="fp4",
            bnb_4bit_compute_dtype=dtype,
            bnb_4bit_use_double_quant=double_q,
        )
    log("model", f"Configuring QLoRA 4-bit NF4 quantization (profile={q}, double_quant=True)")
    return BitsAndBytesConfig(
        load_in_4bit=True,
        bnb_4bit_quant_type="nf4",
        bnb_4bit_compute_dtype=dtype,
        bnb_4bit_use_double_quant=True,
    )


def train_text_or_vision(dataset_path, base_model_ref, resume_state=None):
    import torch
    from torch.utils.data import Dataset, DataLoader
    import transformers
    from transformers import AutoConfig, AutoTokenizer, AutoModelForCausalLM, get_cosine_schedule_with_warmup
    from peft import LoraConfig, PeftModel, get_peft_model, prepare_model_for_kbit_training

    samples, eval_pairs = load_openai_jsonl_samples(dataset_path)
    log("dataset", f"Parsed {len(samples)} OpenAI training examples from {DATASET_NAME}", progress=16)

    repo_id, subfile = split_hf_repo_and_file(base_model_ref)
    if subfile:
        log("model", f"Resolved Hugging Face repository {repo_id} (weight file hint: {subfile})", progress=18)

    tok_kwargs = {"trust_remote_code": True}
    if HF_TOKEN:
        tok_kwargs["token"] = HF_TOKEN
    log("model", f"Loading tokenizer & base model: {repo_id}", progress=20)
    try:
        tokenizer = AutoTokenizer.from_pretrained(repo_id, **tok_kwargs)
    except Exception:
        from transformers import AutoProcessor
        proc = AutoProcessor.from_pretrained(repo_id, **tok_kwargs)
        tokenizer = getattr(proc, "tokenizer", proc)
    if tokenizer.pad_token is None:
        tokenizer.pad_token = tokenizer.eos_token

    use_cuda = torch.cuda.is_available()
    has_native_bf16 = False
    if use_cuda:
        try:
            major, _ = torch.cuda.get_device_capability(0)
            has_native_bf16 = major >= 8
        except Exception:
            has_native_bf16 = False
    amp_dtype = torch.bfloat16 if has_native_bf16 else (torch.float16 if use_cuda else torch.float32)
    # Full fine-tuning on FP16-only GPUs (e.g. T4/V100) MUST keep master weights in FP32
    # while autocast computes in FP16; loading trainable weights directly as FP16 causes
    # torch.amp.GradScaler.unscale_() to raise "ValueError: Attempting to unscale FP16 gradients".
    if METHOD == "full" and use_cuda and not has_native_bf16:
        load_dtype = torch.float32
    else:
        load_dtype = amp_dtype
    dtype = amp_dtype

    model_kwargs = {"trust_remote_code": True, "low_cpu_mem_usage": True}
    if HF_TOKEN:
        model_kwargs["token"] = HF_TOKEN
    if METHOD == "qlora" and use_cuda:
        model_kwargs["quantization_config"] = _build_qlora_bnb_config(amp_dtype)
        model_kwargs["device_map"] = "auto"
    else:
        model_kwargs["dtype"] = load_dtype
        if use_cuda:
            model_kwargs["device_map"] = "auto"

    def _from_pretrained_with_dtype_fallback(cls, source_ref):
        try:
            return cls.from_pretrained(source_ref, **model_kwargs)
        except TypeError:
            if "dtype" in model_kwargs:
                fb = dict(model_kwargs)
                fb["torch_dtype"] = fb.pop("dtype")
                return cls.from_pretrained(source_ref, **fb)
            raise

    def _load_language_or_vl_model(source_ref):
        cfg_kwargs = {"trust_remote_code": True}
        if HF_TOKEN:
            cfg_kwargs["token"] = HF_TOKEN
        cfg = None
        try:
            cfg = AutoConfig.from_pretrained(source_ref, **cfg_kwargs)
        except Exception:
            cfg = None

        archs = list(getattr(cfg, "architectures", None) or []) if cfg is not None else []
        model_type = str(getattr(cfg, "model_type", "") or "").lower() if cfg is not None else ""
        is_vl = False
        if cfg is not None:
            if (
                hasattr(cfg, "vision_config")
                or hasattr(cfg, "visual")
                or hasattr(cfg, "image_token_id")
                or "vl" in model_type
                or "vision" in model_type
                or any(
                    a.endswith("ForConditionalGeneration") or "VL" in a or "Vision" in a
                    for a in archs
                )
            ):
                is_vl = True

        candidates = []
        if is_vl:
            for arch_name in archs:
                cls = getattr(transformers, arch_name, None)
                if cls is not None and cls not in candidates:
                    candidates.append(cls)
            for auto_name in ("AutoModelForImageTextToText", "AutoModelForVision2Seq"):
                cls = getattr(transformers, auto_name, None)
                if cls is not None and cls not in candidates:
                    candidates.append(cls)
            if AutoModelForCausalLM not in candidates:
                candidates.append(AutoModelForCausalLM)
        else:
            candidates.append(AutoModelForCausalLM)
            for arch_name in archs:
                cls = getattr(transformers, arch_name, None)
                if cls is not None and cls not in candidates:
                    candidates.append(cls)
            for auto_name in ("AutoModelForImageTextToText", "AutoModelForVision2Seq"):
                cls = getattr(transformers, auto_name, None)
                if cls is not None and cls not in candidates:
                    candidates.append(cls)

        last_err = None
        for cls in candidates:
            try:
                loaded = _from_pretrained_with_dtype_fallback(cls, source_ref)
                log("model", f"Loaded base model with {cls.__name__} (arch={archs or [model_type or 'auto']})", progress=23)
                return loaded
            except (ValueError, KeyError, NotImplementedError, AttributeError) as exc:
                last_err = exc
                continue
        if last_err is not None:
            raise last_err
        return _from_pretrained_with_dtype_fallback(AutoModelForCausalLM, source_ref)

    resumed_model_dir = Path(resume_state["_dir"]) / "checkpoint_model" if resume_state else None
    if METHOD == "full" and resumed_model_dir and resumed_model_dir.exists():
        log("resume", "Loading full fine-tuned weights from saved checkpoint...", progress=24)
        model = _load_language_or_vl_model(str(resumed_model_dir))
    else:
        model = _load_language_or_vl_model(repo_id)
    try:
        model.config.use_cache = False
    except Exception:
        pass
    text_cfg = getattr(model.config, "text_config", None)
    if text_cfg is not None:
        try:
            text_cfg.use_cache = False
        except Exception:
            pass

    if METHOD in ("lora", "qlora", "sft", "dpo"):
        if METHOD == "qlora" and use_cuda:
            try:
                model = prepare_model_for_kbit_training(
                    model,
                    use_gradient_checkpointing=True,
                    gradient_checkpointing_kwargs={"use_reentrant": False},
                )
            except TypeError:
                model = prepare_model_for_kbit_training(model, use_gradient_checkpointing=True)
                try:
                    model.gradient_checkpointing_enable(gradient_checkpointing_kwargs={"use_reentrant": False})
                except Exception:
                    pass
        elif use_cuda:
            # Always enable gradient checkpointing for LoRA/SFT/DPO on CUDA GPUs
            # (essential on 16GB T4/L4 GPUs to avoid storing all transformer activations in VRAM).
            try:
                model.gradient_checkpointing_enable(gradient_checkpointing_kwargs={"use_reentrant": False})
            except Exception:
                try:
                    model.gradient_checkpointing_enable()
                except Exception:
                    pass
            if hasattr(model, "enable_input_require_grads"):
                try:
                    model.enable_input_require_grads()
                except Exception:
                    pass
        if resumed_model_dir and (resumed_model_dir / "adapter_config.json").exists():
            log("resume", "Re-attaching saved PEFT adapter weights from checkpoint...", progress=26)
            model = PeftModel.from_pretrained(model, str(resumed_model_dir), is_trainable=True)
        else:
            linear_names = set()
            for name, mod in model.named_modules():
                cls_name = mod.__class__.__name__.lower()
                if "linear" in cls_name or "conv1d" in cls_name:
                    leaf = name.split(".")[-1]
                    if leaf not in ("lm_head", "embed_tokens", "wte", "wpe"):
                        linear_names.add(leaf)
            preferred = [n for n in ("q_proj", "k_proj", "v_proj", "o_proj", "gate_proj", "up_proj", "down_proj", "c_attn", "c_proj", "query_key_value") if n in linear_names]
            target_modules = preferred if preferred else (sorted(linear_names)[:4] if linear_names else "all-linear")
            lora_cfg = LoraConfig(
                r=16,
                lora_alpha=32,
                lora_dropout=0.05,
                bias="none",
                task_type="CAUSAL_LM",
                target_modules=target_modules,
            )
            model = get_peft_model(model, lora_cfg)
        if use_cuda and hasattr(model, "enable_input_require_grads"):
            try:
                model.enable_input_require_grads()
            except Exception:
                pass
        trainable = sum(p.numel() for p in model.parameters() if p.requires_grad)
        total_p = sum(p.numel() for p in model.parameters())
        log("model", f"PEFT {METHOD.upper()} adapter ready: trainable={trainable:,} / {total_p:,} ({100.0 * trainable / max(1, total_p):.2f}%%)", progress=28)
    else:
        if use_cuda:
            try:
                model.gradient_checkpointing_enable(gradient_checkpointing_kwargs={"use_reentrant": False})
            except Exception:
                try:
                    model.gradient_checkpointing_enable()
                except Exception:
                    pass
        log("model", f"Full fine-tuning initialized on {sum(p.numel() for p in model.parameters()):,} parameters", progress=28)

    max_len = 512 if use_cuda else 256
    pad_id = tokenizer.pad_token_id if tokenizer.pad_token_id is not None else (tokenizer.eos_token_id or 0)
    encoded = [
        tokenizer(t, truncation=True, max_length=max_len, padding=False)
        for t in samples
    ]

    class SimpleTextDataset(Dataset):
        def __init__(self, items):
            self.items = items
        def __len__(self):
            return len(self.items)
        def __getitem__(self, idx):
            return self.items[idx]

    def dynamic_collate(batch_items):
        longest = max(len(it["input_ids"]) for it in batch_items)
        padded_len = min(max_len, ((longest + 7) // 8) * 8)
        if padded_len < 8:
            padded_len = max(1, longest)
        ids_rows = []
        mask_rows = []
        label_rows = []
        for it in batch_items:
            ids = list(it["input_ids"][:padded_len])
            mask = list(it["attention_mask"][:padded_len])
            pad_n = padded_len - len(ids)
            if pad_n > 0:
                ids.extend([pad_id] * pad_n)
                mask.extend([0] * pad_n)
            labels = [tok if m == 1 else -100 for tok, m in zip(ids, mask)]
            ids_rows.append(ids)
            mask_rows.append(mask)
            label_rows.append(labels)
        return {
            "input_ids": torch.tensor(ids_rows, dtype=torch.long),
            "attention_mask": torch.tensor(mask_rows, dtype=torch.long),
            "labels": torch.tensor(label_rows, dtype=torch.long),
        }

    total_vram_gb = 0.0
    if use_cuda:
        try:
            total_vram_gb = torch.cuda.get_device_properties(0).total_memory / (1024.0 ** 3)
        except Exception:
            total_vram_gb = 16.0
    vocab_size = int(getattr(model.config, "vocab_size", 0) or getattr(getattr(model.config, "text_config", None), "vocab_size", 0) or 0)
    if use_cuda:
        # Large-vocabulary models (e.g. Qwen2.5 151k vocab) allocate batch_size * seq_len * vocab_size * 4 bytes
        # for FP32 cross-entropy logits (~1.16 GiB at batch_size=4, seq_len=512). Scale micro-batch to VRAM.
        if total_vram_gb <= 18.0 or (total_vram_gb <= 26.0 and vocab_size >= 100000):
            batch_size = 1
            grad_accum = 16 if len(samples) >= 16 else max(1, len(samples))
        elif total_vram_gb <= 28.0:
            batch_size = 2
            grad_accum = 8 if len(samples) >= 16 else max(1, len(samples) // 2)
        else:
            batch_size = 4
            grad_accum = 4 if len(samples) >= 16 else 1
        log("env", f"Memory plan: vram={total_vram_gb:.1f}GiB vocab={vocab_size} batch_size={batch_size} grad_accum={grad_accum} max_len={max_len}")
    else:
        batch_size = 1
        grad_accum = 4 if len(samples) >= 16 else 1
    gen = torch.Generator()
    gen.manual_seed(42)
    loader = DataLoader(
        SimpleTextDataset(encoded),
        batch_size=batch_size,
        shuffle=True,
        generator=gen,
        collate_fn=dynamic_collate,
    )

    device = next(model.parameters()).device
    # Guarantee no trainable parameter remains in FP16 before GradScaler.unscale_() runs
    if use_cuda and amp_dtype == torch.float16:
        for p in model.parameters():
            if p.requires_grad and p.dtype == torch.float16:
                p.data = p.data.float()
    trainable_params = [p for p in model.parameters() if p.requires_grad]
    lr_val = 2e-4 if METHOD != "full" else 5e-5
    optimizer = None
    if METHOD == "qlora" and use_cuda:
        try:
            import bitsandbytes as bnb
            optimizer = bnb.optim.PagedAdamW8bit(trainable_params, lr=lr_val, weight_decay=0.01)
        except Exception:
            optimizer = None
    if optimizer is None:
        optimizer = torch.optim.AdamW(trainable_params, lr=lr_val, weight_decay=0.01)

    steps_per_epoch = max(1, math.ceil(len(loader) / grad_accum))
    total_steps = max(1, steps_per_epoch * EPOCHS)
    scheduler = get_cosine_schedule_with_warmup(optimizer, num_warmup_steps=max(1, total_steps // 10), num_training_steps=total_steps)
    has_fp16_trainable = any(p.dtype == torch.float16 for p in trainable_params)
    use_fp16_amp = use_cuda and amp_dtype == torch.float16 and not has_fp16_trainable
    use_bf16_amp = use_cuda and amp_dtype == torch.bfloat16
    try:
        scaler = torch.amp.GradScaler("cuda", enabled=use_fp16_amp)
    except Exception:
        scaler = torch.cuda.amp.GradScaler(enabled=use_fp16_amp)

    trained_tokens = int(resume_state.get("trained_tokens", 0)) if resume_state else 0
    loss_history = list(resume_state.get("loss_history", [])) if resume_state else []
    resumed_completed_epoch = int(resume_state.get("completed_epoch", 0)) if resume_state else 0
    resumed_global_step = int(resume_state.get("global_step", 0)) if resume_state else 0
    global_step = resumed_global_step
    last_loss = float(loss_history[-1]["loss"]) if loss_history else 0.0

    if resume_state:
        opt_file = Path(resume_state["_dir"]) / "optimizer.pt"
        if opt_file.exists():
            try:
                optimizer.load_state_dict(torch.load(str(opt_file), map_location=device))
            except Exception:
                pass
        sched_file = Path(resume_state["_dir"]) / "scheduler.pt"
        if sched_file.exists():
            try:
                scheduler.load_state_dict(torch.load(str(sched_file), map_location="cpu"))
            except Exception:
                scheduler.last_epoch = resumed_global_step
        else:
            scheduler.last_epoch = resumed_global_step

    model.train()
    if use_cuda:
        torch.cuda.empty_cache()
    last_ckpt_time = time.time()

    def _forward_backward_micro(sub_batch, scale_div):
        if use_fp16_amp or use_bf16_amp:
            with torch.amp.autocast("cuda", dtype=dtype):
                sub_out = model(**sub_batch)
                sub_loss = sub_out.loss / scale_div
        else:
            sub_out = model(**sub_batch)
            sub_loss = sub_out.loss / scale_div
        if use_fp16_amp:
            scaler.scale(sub_loss).backward()
        else:
            sub_loss.backward()
        val = float(sub_out.loss.detach().cpu().item())
        del sub_out, sub_loss
        return val

    for ep in range(resumed_completed_epoch + 1, EPOCHS + 1):
        ep_loss_sum = 0.0
        ep_batches = 0
        ep_step_base = (ep - 1) * steps_per_epoch
        steps_already_done_in_ep = max(0, resumed_global_step - ep_step_base) if ep == resumed_completed_epoch + 1 else 0
        skip_batches = steps_already_done_in_ep * grad_accum
        if skip_batches > 0:
            log("resume", f"Skipping {steps_already_done_in_ep} already-completed step(s) in epoch {ep}/{EPOCHS}")

        optimizer.zero_grad(set_to_none=True)
        for b_idx, batch in enumerate(loader, start=1):
            if b_idx <= skip_batches:
                continue
            batch_dev = {k: v.to(device, non_blocking=True) for k, v in batch.items()}
            try:
                raw_loss = _forward_backward_micro(batch_dev, grad_accum)
            except torch.cuda.OutOfMemoryError:
                del batch_dev
                gc.collect()
                torch.cuda.empty_cache()
                bsz = int(batch["input_ids"].shape[0])
                seq_cur = int(batch["input_ids"].shape[1])
                if bsz > 1:
                    log("env", f"CUDA OOM on batch_size={bsz}; retrying as single-sample micro-batches")
                    losses = []
                    for s_i in range(bsz):
                        mb = {k: v[s_i:s_i+1].to(device, non_blocking=True) for k, v in batch.items()}
                        losses.append(_forward_backward_micro(mb, grad_accum * bsz))
                        del mb
                    raw_loss = sum(losses) / max(1, len(losses))
                elif seq_cur > 256:
                    trimmed_len = max(128, seq_cur // 2)
                    log("env", f"CUDA OOM at seq_len={seq_cur}; retrying truncated to {trimmed_len} tokens")
                    mb = {k: v[:, :trimmed_len].to(device, non_blocking=True) for k, v in batch.items()}
                    raw_loss = _forward_backward_micro(mb, grad_accum)
                    del mb
                else:
                    raise
            last_loss = raw_loss
            ep_loss_sum += raw_loss
            ep_batches += 1
            trained_tokens += int(batch["attention_mask"].sum().item())

            if (b_idx %% grad_accum == 0) or (b_idx == len(loader)):
                if use_fp16_amp:
                    scaler.unscale_(optimizer)
                    torch.nn.utils.clip_grad_norm_(trainable_params, 1.0)
                    prev_scale = scaler.get_scale()
                    scaler.step(optimizer)
                    scaler.update()
                    if scaler.get_scale() >= prev_scale:
                        scheduler.step()
                else:
                    torch.nn.utils.clip_grad_norm_(trainable_params, 1.0)
                    optimizer.step()
                    scheduler.step()
                optimizer.zero_grad(set_to_none=True)
                global_step += 1
                pct = min(90, 30 + int(60.0 * global_step / total_steps))

                if global_step == 1 or global_step %% max(1, total_steps // 20) == 0 or global_step == total_steps:
                    lr = scheduler.get_last_lr()[0]
                    log("train", f"Epoch {ep}/{EPOCHS} | step {global_step}/{total_steps} | loss={raw_loss:.4f} | lr={lr:.2e} | tokens={trained_tokens:,}", progress=pct, trained_tokens=trained_tokens)

                if (global_step %% 40 == 0 or (time.time() - last_ckpt_time) >= 300) and global_step < total_steps:
                    save_and_upload_checkpoint(
                        model, optimizer, ep - 1, ep, global_step, trained_tokens, loss_history, pct, is_epoch_end=False, scheduler=scheduler
                    )
                    last_ckpt_time = time.time()

        avg_ep_loss = ep_loss_sum / max(1, ep_batches)
        loss_history.append({"epoch": ep, "loss": round(avg_ep_loss, 6), "trained_tokens": trained_tokens})
        pct = min(91, 30 + int(60.0 * global_step / total_steps))
        save_and_upload_checkpoint(
            model, optimizer, ep, ep, global_step, trained_tokens, loss_history, pct, is_epoch_end=True, scheduler=scheduler
        )
        last_ckpt_time = time.time()

    eval_samples = []
    try:
        eval_samples = run_post_training_eval(model, tokenizer, eval_pairs, device)
    except Exception as eval_exc:
        log("eval", f"Automatic post-training evaluation skipped: {eval_exc}")
    eval_report = _build_eval_summary(loss_history, eval_samples)

    log("export", "Saving final trained weights (.safetensors) & tokenizer...", progress=93, trained_tokens=trained_tokens)
    model.save_pretrained(str(OUTPUT_DIR), safe_serialization=True)
    tokenizer.save_pretrained(str(OUTPUT_DIR))
    return {
        "trained_tokens": trained_tokens,
        "sample_count": len(samples),
        "final_loss": round(last_loss, 6),
        "loss_history": loss_history,
        "eval_report": eval_report,
    }


def train_image_diffusion(dataset_path, base_model_ref, resume_state=None):
    import torch
    import torch.nn.functional as F
    from PIL import Image
    from diffusers import StableDiffusionPipeline, DDPMScheduler
    from peft import LoraConfig, PeftModel, get_peft_model

    img_dir = WORK_DIR / "images"
    img_dir.mkdir(parents=True, exist_ok=True)
    if str(dataset_path).lower().endswith(".zip"):
        with zipfile.ZipFile(dataset_path, "r") as zf:
            zf.extractall(img_dir)
    else:
        shutil.copy2(dataset_path, img_dir / Path(dataset_path).name)

    image_paths = sorted(p for p in img_dir.rglob("*") if p.suffix.lower() in (".png", ".jpg", ".jpeg", ".webp"))
    if not image_paths:
        raise RuntimeError("No training images (.png/.jpg/.webp) found in image dataset archive")
    log("dataset", f"Found {len(image_paths)} training images", progress=16)

    use_cuda = torch.cuda.is_available()
    dtype = torch.float16 if use_cuda else torch.float32
    pipe_kwargs = {"torch_dtype": dtype, "safety_checker": None}
    if HF_TOKEN:
        pipe_kwargs["token"] = HF_TOKEN

    repo_id, subfile = split_hf_repo_and_file(base_model_ref)
    resolved_ref = base_model_ref
    if subfile and subfile.lower().endswith((".safetensors", ".ckpt")):
        from huggingface_hub import hf_hub_download
        log("model", f"Downloading single diffusion weight file {repo_id}/{subfile}...", progress=20)
        resolved_ref = hf_hub_download(repo_id=repo_id, filename=subfile, token=HF_TOKEN or None)

    log("model", f"Loading diffusion pipeline: {resolved_ref}", progress=22)
    if str(resolved_ref).lower().endswith((".safetensors", ".ckpt")) and os.path.exists(str(resolved_ref)):
        pipe = StableDiffusionPipeline.from_single_file(str(resolved_ref), **pipe_kwargs)
    else:
        pipe = StableDiffusionPipeline.from_pretrained(repo_id, **pipe_kwargs)

    device = torch.device("cuda" if use_cuda else "cpu")
    vae = pipe.vae.to(device).eval()
    text_encoder = pipe.text_encoder.to(device).eval()
    unet = pipe.unet.to(device)
    tokenizer = pipe.tokenizer
    noise_scheduler = DDPMScheduler.from_config(pipe.scheduler.config)

    vae.requires_grad_(False)
    text_encoder.requires_grad_(False)
    resumed_model_dir = Path(resume_state["_dir"]) / "checkpoint_model" if resume_state else None
    if METHOD != "full":
        if resumed_model_dir and (resumed_model_dir / "adapter_config.json").exists():
            log("resume", "Re-attaching saved diffusion LoRA checkpoint...", progress=26)
            unet = PeftModel.from_pretrained(unet, str(resumed_model_dir), is_trainable=True)
        else:
            lora_cfg = LoraConfig(r=8, lora_alpha=16, target_modules=["to_q", "to_k", "to_v", "to_out.0"])
            unet = get_peft_model(unet, lora_cfg)
    elif resumed_model_dir and resumed_model_dir.exists():
        from diffusers import UNet2DConditionModel
        log("resume", "Loading saved full UNet checkpoint...", progress=26)
        unet = UNet2DConditionModel.from_pretrained(str(resumed_model_dir), torch_dtype=dtype).to(device)
    unet.train()

    optimizer = torch.optim.AdamW([p for p in unet.parameters() if p.requires_grad], lr=1e-4)
    total_steps = max(1, len(image_paths) * EPOCHS)
    resumed_completed_epoch = int(resume_state.get("completed_epoch", 0)) if resume_state else 0
    resumed_step = int(resume_state.get("global_step", 0)) if resume_state else 0
    step = resumed_step
    trained_tokens = int(resume_state.get("trained_tokens", 0)) if resume_state else 0
    loss_history = list(resume_state.get("loss_history", [])) if resume_state else []
    last_loss = float(loss_history[-1]["loss"]) if loss_history else 0.0

    if resume_state:
        opt_file = Path(resume_state["_dir"]) / "optimizer.pt"
        if opt_file.exists():
            try:
                optimizer.load_state_dict(torch.load(str(opt_file), map_location=device))
            except Exception:
                pass

    last_ckpt_time = time.time()
    for ep in range(resumed_completed_epoch + 1, EPOCHS + 1):
        ep_loss = 0.0
        ep_count = 0
        ep_step_base = (ep - 1) * len(image_paths)
        skip_imgs = max(0, resumed_step - ep_step_base) if ep == resumed_completed_epoch + 1 else 0
        for idx, img_path in enumerate(image_paths, start=1):
            if idx <= skip_imgs:
                continue
            cap_path = img_path.with_suffix(".txt")
            caption = cap_path.read_text(encoding="utf-8", errors="ignore").strip() if cap_path.exists() else img_path.stem.replace("_", " ")
            img = Image.open(img_path).convert("RGB").resize((512, 512))
            arr = torch.tensor(list(img.getdata()), dtype=torch.float32).view(512, 512, 3).permute(2, 0, 1).unsqueeze(0)
            pixel_values = (arr / 127.5 - 1.0).to(device=device, dtype=dtype)

            with torch.no_grad():
                latents = vae.encode(pixel_values).latent_dist.sample() * vae.config.scaling_factor
                tok = tokenizer(caption, padding="max_length", max_length=tokenizer.model_max_length, truncation=True, return_tensors="pt").input_ids.to(device)
                encoder_hidden_states = text_encoder(tok)[0]

            noise = torch.randn_like(latents)
            timesteps = torch.randint(0, noise_scheduler.config.num_train_timesteps, (1,), device=device).long()
            noisy_latents = noise_scheduler.add_noise(latents, noise, timesteps)
            noise_pred = unet(noisy_latents, timesteps, encoder_hidden_states).sample
            loss = F.mse_loss(noise_pred.float(), noise.float(), reduction="mean")
            optimizer.zero_grad()
            loss.backward()
            optimizer.step()

            step += 1
            raw_loss = float(loss.detach().cpu().item())
            last_loss = raw_loss
            ep_loss += raw_loss
            ep_count += 1
            trained_tokens += 256
            pct = min(90, 30 + int(60.0 * step / total_steps))
            if step == 1 or step %% max(1, total_steps // 15) == 0 or step == total_steps:
                log("train", f"Epoch {ep}/{EPOCHS} | step {step}/{total_steps} | mse_loss={raw_loss:.4f}", progress=pct, trained_tokens=trained_tokens)
            if (step %% 25 == 0 or (time.time() - last_ckpt_time) >= 180) and step < total_steps:
                save_and_upload_checkpoint(unet, optimizer, ep - 1, ep, step, trained_tokens, loss_history, pct, is_epoch_end=False)
                last_ckpt_time = time.time()

        avg_loss = ep_loss / max(1, ep_count)
        loss_history.append({"epoch": ep, "loss": round(avg_loss, 6), "trained_tokens": trained_tokens})
        pct = min(91, 30 + int(60.0 * step / total_steps))
        save_and_upload_checkpoint(unet, optimizer, ep, ep, step, trained_tokens, loss_history, pct, is_epoch_end=True)
        last_ckpt_time = time.time()

    eval_report = _build_eval_summary(loss_history, [])
    log("export", "Saving trained diffusion LoRA / UNet weights (.safetensors)...", progress=93, trained_tokens=trained_tokens)
    unet.save_pretrained(str(OUTPUT_DIR), safe_serialization=True)
    return {
        "trained_tokens": trained_tokens,
        "sample_count": len(image_paths),
        "final_loss": round(last_loss, 6),
        "loss_history": loss_history,
        "eval_report": eval_report,
    }


def package_zip(metrics, started_at):
    finished_at = int(time.time())
    details = {
        "job_id": JOB_ID,
        "fine_tuned_model": FINE_TUNED_MODEL,
        "base_model": BASE_MODEL,
        "task_type": TASK_TYPE,
        "method": METHOD,
        "quantization": QUANTIZATION,
        "epochs": EPOCHS,
        "dataset_file": DATASET_NAME,
        "trained_tokens": metrics["trained_tokens"],
        "sample_count": metrics["sample_count"],
        "final_loss": metrics["final_loss"],
        "loss_history": metrics["loss_history"],
        "eval_report": metrics.get("eval_report"),
        "started_at": started_at,
        "finished_at": finished_at,
        "elapsed_seconds": max(1, finished_at - started_at),
        "real_training": True,
    }
    details_path = WORK_DIR / "training_details.json"
    details_path.write_text(json.dumps(details, indent=2), encoding="utf-8")

    with zipfile.ZipFile(OUTPUT_ZIP_PATH, "w", allowZip64=True) as zf:
        for f in OUTPUT_DIR.rglob("*"):
            if f.is_file():
                zf.write(f, arcname=str(f.relative_to(OUTPUT_DIR)).replace("\\", "/"), compress_type=_zip_compression_for(f))
        for f in CHECKPOINTS_DIR.rglob("*"):
            if f.is_file():
                zf.write(f, arcname="checkpoints/" + str(f.relative_to(CHECKPOINTS_DIR)).replace("\\", "/"), compress_type=_zip_compression_for(f))
        zf.write(details_path, arcname="training_details.json", compress_type=zipfile.ZIP_DEFLATED)
        if LOG_FILE.exists():
            zf.write(LOG_FILE, arcname="training.log", compress_type=zipfile.ZIP_DEFLATED)

    size_bytes = os.path.getsize(OUTPUT_ZIP_PATH)
    log("export", f"Packaged real fine-tuned archive ({size_bytes / (1024 * 1024):.2f} MB)", progress=96, trained_tokens=metrics["trained_tokens"])
    return size_bytes


def upload_artifact_zip(metrics):
    if not UPLOAD_CHUNK_URL:
        return False
    log("upload", "Uploading trained model archive (.zip) via 16 MB streaming chunks...", progress=97, trained_tokens=metrics["trained_tokens"])
    ok = _upload_chunked(
        "artifact",
        OUTPUT_ZIP_PATH,
        {"trained_tokens": metrics["trained_tokens"]},
        log_progress=True,
    )
    if ok:
        log("upload", "Trained model archive (.zip) uploaded to platform storage", progress=99, trained_tokens=metrics["trained_tokens"])
    return ok


def main():
    started_at = int(time.time())
    hb_stop = None
    try:
        hb_stop = _start_heartbeat_thread()
        q_suffix = f", quantization={QUANTIZATION}" if METHOD == "qlora" and QUANTIZATION else ""
        log("boot", f"Starting real fine-tuning job {JOB_ID} (task={TASK_TYPE}, method={METHOD}{q_suffix}, epochs={EPOCHS})", progress=2)
        ensure_packages()

        ds_ext = Path(DATASET_NAME).suffix or ".jsonl"
        local_ds = WORK_DIR / ("dataset" + ds_ext)
        env_ds = os.environ.get("FT_LOCAL_DATASET", "").strip()
        if env_ds and os.path.exists(env_ds):
            local_ds = Path(env_ds)
            log("dataset", f"Using local staged dataset ({local_ds.name})", progress=12)
        elif os.path.exists("dataset" + ds_ext):
            local_ds = Path("dataset" + ds_ext)
            log("dataset", f"Using uploaded runtime dataset ({local_ds.name})", progress=12)
        else:
            download_file(DATASET_URL, local_ds, f"dataset ({DATASET_NAME})")

        base_ref = BASE_MODEL
        env_bm = os.environ.get("FT_LOCAL_BASE_MODEL", "").strip()
        if env_bm and os.path.exists(env_bm):
            local_bm = Path(env_bm)
            log("model", f"Using uploaded local base weights ({local_bm.name})", progress=14)
            if str(local_bm).lower().endswith(".zip"):
                bm_dir = WORK_DIR / "base_model_dir"
                bm_dir.mkdir(parents=True, exist_ok=True)
                with zipfile.ZipFile(local_bm, "r") as zf:
                    zf.extractall(bm_dir)
                base_ref = str(bm_dir)
            else:
                base_ref = str(local_bm)
        elif BASE_MODEL_URL:
            bm_name = Path(BASE_MODEL).name or "base_model.safetensors"
            local_bm = WORK_DIR / bm_name
            download_file(BASE_MODEL_URL, local_bm, f"base model ({bm_name})")
            if str(local_bm).lower().endswith(".zip"):
                bm_dir = WORK_DIR / "base_model_dir"
                bm_dir.mkdir(parents=True, exist_ok=True)
                with zipfile.ZipFile(local_bm, "r") as zf:
                    zf.extractall(bm_dir)
                base_ref = str(bm_dir)
            else:
                base_ref = str(local_bm)

        resume_state = restore_resume_checkpoint()

        if TASK_TYPE == "image":
            metrics = train_image_diffusion(local_ds, base_ref, resume_state=resume_state)
        else:
            metrics = train_text_or_vision(local_ds, base_ref, resume_state=resume_state)

        zip_bytes = package_zip(metrics, started_at)
        uploaded = False
        try:
            uploaded = upload_artifact_zip(metrics)
        except Exception as up_exc:
            log("error", f"Artifact chunked upload error: {up_exc}")
            # If no proxy fallback is possible, surface upload error clearly without pretending training failed
            if not Path(OUTPUT_ZIP_PATH).exists():
                raise
            Path("ft_done.json").write_text(
                json.dumps({"status": "upload_retry", "uploaded": False, "output_zip_bytes": zip_bytes, "upload_error": str(up_exc), **metrics}),
                encoding="utf-8",
            )
            raise RuntimeError(f"artifact upload failed after training completed: {up_exc}")

        Path("ft_done.json").write_text(
            json.dumps({"status": "succeeded", "uploaded": uploaded, "output_zip_bytes": zip_bytes, **metrics}),
            encoding="utf-8",
        )
        _post_callback({
            "status": "succeeded",
            "progress": 100,
            "trained_tokens": metrics["trained_tokens"],
            "fine_tuned_model": FINE_TUNED_MODEL,
            "eval_report": metrics.get("eval_report"),
        })
        log("done", f"Real fine-tuning completed (final_loss={metrics['final_loss']}, trained_tokens={metrics['trained_tokens']:,})", progress=100, trained_tokens=metrics["trained_tokens"])
    except Exception as exc:
        err_text = f"{exc}\n{traceback.format_exc()[-800:]}"
        log("error", f"Training failed: {exc}")
        Path("ft_error.txt").write_text(err_text, encoding="utf-8")
        _post_callback({"status": "failed", "error": str(exc)})
        sys.exit(1)
    finally:
        if hb_stop is not None:
            try:
                hb_stop.set()
            except Exception:
                pass
        gc.collect()


if __name__ == "__main__":
    main()
`,
		pyStr(cfg.JobID),
		pyStr(cfg.FineTunedModel),
		pyStr(cfg.BaseModel),
		pyStr(cfg.BaseModelURL),
		pyStr(cfg.ModelSource),
		pyStr(cfg.DatasetURL),
		pyStr(cfg.DatasetName),
		pyStr(task),
		pyStr(method),
		pyStr(quantization),
		epochs,
		pyStr(cfg.Accelerator),
		pyStr(cfg.CallbackURL),
		pyStr(cfg.CheckpointURL),
		pyStr(cfg.UploadChunkURL),
		pyStr(cfg.ResumeCheckpointURL),
		pyStr(cfg.ArtifactURL),
		pyStr(cfg.CallbackToken),
		pyStr(cfg.HFToken),
		pyStr(outZip),
	)
}
