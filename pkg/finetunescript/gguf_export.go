package finetunescript

import (
	"fmt"
	"strings"
)

// GGUFExportConfig configures the Python conversion script that merges a trained
// LoRA/QLoRA adapter (or full weights) from a fine-tuning archive and exports a
// GGUF binary (unquantized F16/BF16 or llama.cpp quantized Q8_0/Q6_K/Q5_K_M/Q4_K_M/etc.).
type GGUFExportConfig struct {
	JobID          string
	BaseModel      string
	FineTunedModel string
	Method         string
	Quantization   string // F16, BF16, Q8_0, Q6_K, Q5_K_M, Q5_0, Q4_K_M, Q4_K_S, Q4_0, Q3_K_M, Q2_K, etc.
	ArtifactURL    string
	UploadChunkURL string
	CallbackToken  string
	HFToken        string
}

// GenerateGGUFExportScript builds a standalone Python script that converts a fine-tuned
// model archive into a single GGUF file with the requested precision/quantization and
// streams it back to the server in 16 MB chunks.
func GenerateGGUFExportScript(cfg GGUFExportConfig) string {
	quant := strings.ToUpper(strings.TrimSpace(cfg.Quantization))
	if quant == "" {
		quant = "Q4_K_M"
	}
	return fmt.Sprintf(`#!/usr/bin/env python3
"""1-Click GGUF Export Worker: merges adapter weights and converts to GGUF (%s)."""
import json
import os
import shutil
import subprocess
import sys
import time
import urllib.parse
import urllib.request
import uuid
import zipfile
from pathlib import Path

JOB_ID = %q
BASE_MODEL = %q
FINE_TUNED_MODEL = %q
METHOD = %q
QUANTIZATION = %q
ARTIFACT_URL = %q
UPLOAD_CHUNK_URL = %q
CALLBACK_TOKEN = %q
HF_TOKEN = %q

WORK_DIR = Path("gguf_work")
WORK_DIR.mkdir(parents=True, exist_ok=True)
STATUS_FILE = Path("gguf_status.json")
CHUNK_BYTES = 16 * 1024 * 1024


def report(status, message, progress=0, size_bytes=0):
    print(f"[gguf] {message}", flush=True)
    try:
        STATUS_FILE.write_text(json.dumps({
            "status": status,
            "message": message,
            "progress": int(progress),
            "quantization": QUANTIZATION,
            "size_bytes": int(size_bytes),
            "updated_at": int(time.time()),
        }), encoding="utf-8")
    except Exception:
        pass


def run_cmd(cmd, cwd=None):
    res = subprocess.run(cmd, cwd=cwd, capture_output=True, text=True)
    if res.returncode != 0:
        tail = (res.stderr or res.stdout or "")[-800:]
        raise RuntimeError(f"command failed ({' '.join(cmd[:3])}): {tail}")
    return res.stdout


def download_artifact(dst):
    report("converting", "Downloading trained model archive...", 8)
    headers = {"User-Agent": "new-api-gguf-exporter/1.0"}
    if CALLBACK_TOKEN:
        headers["Authorization"] = f"Bearer {CALLBACK_TOKEN}"
    req = urllib.request.Request(ARTIFACT_URL, headers=headers)
    with urllib.request.urlopen(req, timeout=900) as resp, open(dst, "wb") as out:
        while True:
            chunk = resp.read(1024 * 1024)
            if not chunk:
                break
            out.write(chunk)


def upload_gguf_chunked(file_path):
    total_size = os.path.getsize(file_path)
    report("converting", f"Uploading GGUF ({total_size / (1024*1024):.1f} MB)...", 85, total_size)
    upload_id = uuid.uuid4().hex[:12]
    sep = "&" if "?" in UPLOAD_CHUNK_URL else "?"
    offset = 0
    with open(file_path, "rb") as f:
        while offset < total_size:
            chunk = f.read(CHUNK_BYTES)
            if not chunk:
                break
            is_final = (offset + len(chunk)) >= total_size
            params = {
                "kind": "gguf",
                "quant": QUANTIZATION,
                "upload_id": upload_id,
                "offset": str(offset),
                "total_size": str(total_size),
                "final": "1" if is_final else "0",
            }
            url = UPLOAD_CHUNK_URL + sep + urllib.parse.urlencode(params)
            last_err = None
            for attempt in range(6):
                try:
                    req = urllib.request.Request(
                        url,
                        data=chunk,
                        headers={
                            "Content-Type": "application/octet-stream",
                            "Content-Length": str(len(chunk)),
                            "Authorization": f"Bearer {CALLBACK_TOKEN}",
                        },
                        method="POST",
                    )
                    with urllib.request.urlopen(req, timeout=240) as resp:
                        resp.read()
                    last_err = None
                    break
                except Exception as exc:
                    last_err = exc
                    time.sleep(min(15, 2 * (attempt + 1)))
            if last_err is not None:
                raise last_err
            offset += len(chunk)
    return total_size


def main():
    try:
        report("converting", f"Preparing GGUF {QUANTIZATION} conversion environment...", 5)
        run_cmd([sys.executable, "-m", "pip", "install", "-q", "transformers", "peft", "accelerate", "safetensors", "sentencepiece", "gguf", "protobuf"])

        zip_path = WORK_DIR / "trained.zip"
        if Path("trained_local.zip").exists():
            shutil.copyfile("trained_local.zip", zip_path)
        else:
            download_artifact(zip_path)

        extracted = WORK_DIR / "extracted"
        if extracted.exists():
            shutil.rmtree(extracted, ignore_errors=True)
        extracted.mkdir(parents=True, exist_ok=True)
        with zipfile.ZipFile(zip_path, "r") as zf:
            zf.extractall(extracted)

        model_dir = extracted / "model" if (extracted / "model").exists() else extracted
        merged_dir = WORK_DIR / "merged_hf"
        merged_dir.mkdir(parents=True, exist_ok=True)

        import torch
        from transformers import AutoModelForCausalLM, AutoTokenizer

        is_adapter = (model_dir / "adapter_config.json").exists()
        if is_adapter:
            report("converting", "Merging PEFT/LoRA adapter into base weights...", 25)
            from peft import PeftModel
            load_kw = {"trust_remote_code": True, "low_cpu_mem_usage": True, "torch_dtype": torch.float16}
            if HF_TOKEN:
                load_kw["token"] = HF_TOKEN
            base = AutoModelForCausalLM.from_pretrained(BASE_MODEL, **load_kw)
            peft_m = PeftModel.from_pretrained(base, str(model_dir))
            merged = peft_m.merge_and_unload()
            merged.save_pretrained(str(merged_dir), safe_serialization=True)
            tok = AutoTokenizer.from_pretrained(str(model_dir), trust_remote_code=True)
            tok.save_pretrained(str(merged_dir))
            del merged, peft_m, base
            if torch.cuda.is_available():
                torch.cuda.empty_cache()
        else:
            report("converting", "Using full fine-tuned weights directly...", 30)
            shutil.copytree(model_dir, merged_dir, dirs_exist_ok=True)

        report("converting", "Preparing llama.cpp GGUF converter...", 45)
        llama_dir = WORK_DIR / "llama.cpp"
        if not llama_dir.exists():
            run_cmd(["git", "clone", "--depth", "1", "https://github.com/ggml-org/llama.cpp.git", str(llama_dir)])

        convert_script = llama_dir / "convert_hf_to_gguf.py"
        if not convert_script.exists():
            raise RuntimeError("convert_hf_to_gguf.py not found in llama.cpp")

        q = QUANTIZATION.upper()
        base_outtype = "bf16" if q == "BF16" else ("q8_0" if q == "Q8_0" else "f16")
        base_gguf = WORK_DIR / f"model-{base_outtype}.gguf"
        report("converting", f"Converting Hugging Face weights to GGUF ({base_outtype})...", 58)
        run_cmd([sys.executable, str(convert_script), str(merged_dir), "--outfile", str(base_gguf), "--outtype", base_outtype])

        final_gguf = base_gguf
        if q not in ("F16", "BF16", "F32", "Q8_0"):
            report("converting", f"Building llama-quantize & quantizing to {q}...", 70)
            build_dir = llama_dir / "build"
            run_cmd(["cmake", "-B", str(build_dir), "-DGGML_CUDA=OFF", "-DLLAMA_CURL=OFF"], cwd=str(llama_dir))
            run_cmd(["cmake", "--build", str(build_dir), "--target", "llama-quantize", "-j", str(os.cpu_count() or 2)], cwd=str(llama_dir))
            quant_bin = build_dir / "bin" / "llama-quantize"
            if not quant_bin.exists():
                quant_bin = build_dir / "llama-quantize"
            if not quant_bin.exists():
                raise RuntimeError("llama-quantize binary was not produced")
            q_gguf = WORK_DIR / f"model-{q}.gguf"
            run_cmd([str(quant_bin), str(base_gguf), str(q_gguf), q])
            final_gguf = q_gguf

        if not final_gguf.exists() or final_gguf.stat().st_size == 0:
            raise RuntimeError("GGUF output file was not produced")

        size_bytes = upload_gguf_chunked(str(final_gguf))
        report("ready", f"GGUF {q} export ready ({size_bytes / (1024*1024):.1f} MB)", 100, size_bytes)
    except Exception as exc:
        report("failed", f"GGUF export failed: {exc}", 0, 0)
        raise


if __name__ == "__main__":
    main()
`, quant, cfg.JobID, cfg.BaseModel, cfg.FineTunedModel, cfg.Method, quant, cfg.ArtifactURL, cfg.UploadChunkURL, cfg.CallbackToken, cfg.HFToken)
}
