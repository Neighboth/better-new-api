package finetunescript

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateTrainingScriptOptimizationsAndMultiFormat(t *testing.T) {
	script := Generate(Config{
		JobID:          "ftjob-test-001",
		FineTunedModel: "my-deepseek-ft",
		BaseModel:      "deepseek-ai/DeepSeek-R1-Distill-Qwen-1.5B",
		DatasetURL:     "https://example.com/train.parquet",
		DatasetName:    "train.parquet",
		TaskType:       "text",
		Method:         "qlora",
		Quantization:   "NF4",
		Epochs:         6,
		Accelerator:    "NVIDIA_TESLA_T4",
		CallbackURL:    "https://example.com/cb",
		UploadChunkURL: "https://example.com/chunk",
		CallbackToken:  "tok-123",
	})

	require.NotEmpty(t, script)
	// Native Ampere+ bf16 check (never emulated bf16 on T4)
	assert.Contains(t, script, "get_device_capability(0)")
	assert.Contains(t, script, "has_native_bf16 = major >= 8")
	// Dynamic per-batch padding instead of static max_length padding
	assert.Contains(t, script, "def dynamic_collate(batch_items):")
	// Background heartbeat thread and clean shutdown
	assert.Contains(t, script, "def _start_heartbeat_thread():")
	assert.Contains(t, script, "hb_stop.set()")
	// Gradient checkpointing non-reentrant and scheduler state resume
	assert.Contains(t, script, "use_reentrant")
	assert.Contains(t, script, "scheduler.pt")
	// 8-bit paged AdamW for QLoRA compact checkpoints
	assert.Contains(t, script, "PagedAdamW8bit")
	// Multi-format OpenAI dataset loader (.jsonl, .json, .parquet, .csv)
	assert.Contains(t, script, "def _iter_openai_records(dataset_path):")
	assert.Contains(t, script, `low.endswith(".parquet")`)
	assert.Contains(t, script, `low.endswith(".csv")`)
	assert.Contains(t, script, `low.endswith(".json")`)
	// Vision-Language / multimodal architecture fallback (Qwen2_5_VLConfig, AutoModelForImageTextToText, AutoProcessor)
	assert.Contains(t, script, "def _load_language_or_vl_model(source_ref):")
	assert.Contains(t, script, "AutoModelForImageTextToText")
	assert.Contains(t, script, "AutoModelForVision2Seq")
	assert.Contains(t, script, "AutoProcessor")
}

func TestGenerateGGUFExportScript(t *testing.T) {
	script := GenerateGGUFExportScript(GGUFExportConfig{
		JobID:          "ftjob-test-001",
		BaseModel:      "Qwen/Qwen2.5-1.5B-Instruct",
		FineTunedModel: "my-qwen-ft",
		Method:         "qlora",
		Quantization:   "q4_k_m",
		ArtifactURL:    "https://example.com/artifact.zip",
		UploadChunkURL: "https://example.com/chunk",
		CallbackToken:  "tok-123",
	})

	require.NotEmpty(t, script)
	assert.Contains(t, script, `QUANTIZATION = "Q4_K_M"`)
	assert.Contains(t, script, "convert_hf_to_gguf.py")
	assert.Contains(t, script, "llama-quantize")
	assert.Contains(t, script, `"kind": "gguf"`)
	assert.Contains(t, script, "merge_and_unload")
}

func TestGenerateFullFineTuningFP32MasterWeightsOnFP16GPU(t *testing.T) {
	script := Generate(Config{
		JobID:          "ftjob-full-t4",
		FineTunedModel: "my-full-ft",
		BaseModel:      "Qwen/Qwen2.5-0.5B-Instruct",
		DatasetURL:     "https://example.com/train.jsonl",
		DatasetName:    "train.jsonl",
		TaskType:       "text",
		Method:         "full",
		Epochs:         3,
		Accelerator:    "NVIDIA_TESLA_T4",
		CallbackURL:    "https://example.com/cb",
		UploadChunkURL: "https://example.com/chunk",
		CallbackToken:  "tok-123",
	})

	require.NotEmpty(t, script)
	assert.Contains(t, script, `if METHOD == "full" and use_cuda and not has_native_bf16:`)
	assert.Contains(t, script, `load_dtype = torch.float32`)
	assert.Contains(t, script, `if p.requires_grad and p.dtype == torch.float16:`)
	assert.Contains(t, script, `has_fp16_trainable = any(p.dtype == torch.float16 for p in trainable_params)`)
	assert.Contains(t, script, `use_fp16_amp = use_cuda and amp_dtype == torch.float16 and not has_fp16_trainable`)
}

func TestGenerateLoRAEnablesGradientCheckpointingAndSmallVRAMBatching(t *testing.T) {
	script := Generate(Config{
		JobID:          "ftjob-lora-t4",
		FineTunedModel: "my-qwen-lora",
		BaseModel:      "Qwen/Qwen2.5-1.5B-Instruct",
		DatasetURL:     "https://example.com/kivi.jsonl",
		DatasetName:    "kivi_tam_openai.jsonl",
		TaskType:       "text",
		Method:         "lora",
		Epochs:         3,
		Accelerator:    "NVIDIA_TESLA_T4",
		CallbackURL:    "https://example.com/cb",
		UploadChunkURL: "https://example.com/chunk",
		CallbackToken:  "tok-123",
	})

	require.NotEmpty(t, script)
	assert.Contains(t, script, `PYTORCH_CUDA_ALLOC_CONF`)
	assert.Contains(t, script, `expandable_segments:True`)
	assert.Contains(t, script, `enable_input_require_grads`)
	assert.Contains(t, script, `total_vram_gb`)
	assert.Contains(t, script, `OutOfMemoryError`)
}
