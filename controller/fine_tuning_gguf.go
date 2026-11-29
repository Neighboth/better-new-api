package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/finetunescript"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// SupportedGGUFQuantizations lists valid 1-click GGUF export profiles (unquantized & quantized).
var SupportedGGUFQuantizations = map[string]bool{
	"F16":     true,
	"BF16":    true,
	"Q8_0":    true,
	"Q6_K":    true,
	"Q5_K_M":  true,
	"Q5_K_S":  true,
	"Q5_0":    true,
	"Q4_K_M":  true,
	"Q4_K_S":  true,
	"Q4_0":    true,
	"Q3_K_M":  true,
	"Q3_K_S":  true,
	"Q2_K":    true,
	"IQ4_XS":  true,
	"IQ3_XXS": true,
}

type ggufExportJobState struct {
	Quantization string `json:"quantization"`
	Status       string `json:"status"` // converting | ready | failed
	Progress     int    `json:"progress"`
	Message      string `json:"message,omitempty"`
	Filename     string `json:"filename,omitempty"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
	UpdatedAt    int64  `json:"updated_at"`
}

var (
	ggufExportMu     sync.Mutex
	ggufExportStates = map[string]*ggufExportJobState{}
)

func sanitizeGGUFQuant(raw string) string {
	q := strings.ToUpper(strings.TrimSpace(raw))
	if q == "" {
		return "Q4_K_M"
	}
	if SupportedGGUFQuantizations[q] {
		return q
	}
	return ""
}

func fineTuningExportsDir(userID int, jobID string) string {
	return filepath.Join(service.FineTuningStorageDirForUser(userID, jobID), "exports")
}

func ggufExportFilename(modelName, jobID, quant string) string {
	slug := sanitizeSlug(modelName)
	if slug == "" {
		slug = sanitizeSlug(jobID)
	}
	return fmt.Sprintf("%s-%s.gguf", slug, strings.ToLower(quant))
}

func ggufExportFilePath(userID int, jobID, quant string) string {
	return filepath.Join(fineTuningExportsDir(userID, jobID), fmt.Sprintf("%s-%s.gguf", jobID, strings.ToUpper(quant)))
}

func listCachedGGUFExports(job *model.FineTuningJob) []ggufExportJobState {
	dir := fineTuningExportsDir(job.UserId, job.JobID)
	byQuant := map[string]ggufExportJobState{}

	if entries, err := os.ReadDir(dir); err == nil {
		prefix := job.JobID + "-"
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".gguf") {
				continue
			}
			info, iErr := ent.Info()
			if iErr != nil || info.Size() <= 0 {
				continue
			}
			quant := strings.TrimSuffix(strings.TrimPrefix(ent.Name(), prefix), ".gguf")
			quant = strings.ToUpper(strings.TrimSpace(quant))
			if quant == "" {
				continue
			}
			byQuant[quant] = ggufExportJobState{
				Quantization: quant,
				Status:       "ready",
				Progress:     100,
				Filename:     ggufExportFilename(job.FineTunedModel, job.JobID, quant),
				SizeBytes:    info.Size(),
				UpdatedAt:    info.ModTime().Unix(),
			}
		}
	}

	ggufExportMu.Lock()
	for key, st := range ggufExportStates {
		if !strings.HasPrefix(key, job.JobID+":") {
			continue
		}
		if existing, ok := byQuant[st.Quantization]; ok && existing.Status == "ready" {
			continue
		}
		byQuant[st.Quantization] = *st
	}
	ggufExportMu.Unlock()

	out := make([]ggufExportJobState, 0, len(byQuant))
	for _, st := range byQuant {
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Quantization < out[j].Quantization
	})
	return out
}

func setGGUFExportState(jobID, quant string, st ggufExportJobState) {
	ggufExportMu.Lock()
	defer ggufExportMu.Unlock()
	st.Quantization = strings.ToUpper(quant)
	st.UpdatedAt = time.Now().Unix()
	ggufExportStates[jobID+":"+st.Quantization] = &st
}

// UserGetFineTuningGGUFExports lists cached and in-progress GGUF exports for a job.
func UserGetFineTuningGGUFExports(c *gin.Context) {
	userId := c.GetInt("id")
	jobID := strings.TrimSpace(c.Param("job_id"))
	job, err := model.GetFineTuningJobByJobID(jobID)
	if err != nil || job.UserId != userId {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Fine-tuning job not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    listCachedGGUFExports(job),
	})
}

// UserExportFineTuningGGUF starts (or immediately serves from cache) a 1-click GGUF
// export of a completed fine-tuned model in the chosen precision/quantization.
func UserExportFineTuningGGUF(c *gin.Context) {
	userId := c.GetInt("id")
	jobID := strings.TrimSpace(c.Param("job_id"))
	job, err := model.GetFineTuningJobByJobID(jobID)
	if err != nil || job.UserId != userId {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Fine-tuning job not found"})
		return
	}
	if job.Status != "succeeded" || strings.TrimSpace(job.ModelFilePath) == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Model archive is not ready for GGUF export"})
		return
	}
	if job.TaskType == "image" || job.TaskType == "audio" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "GGUF export is supported for language and multimodal models"})
		return
	}

	var req struct {
		Quantization string `json:"quantization"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Invalid request payload"})
		return
	}
	quant := sanitizeGGUFQuant(req.Quantization)
	if quant == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "Unsupported GGUF quantization profile"})
		return
	}

	destPath := ggufExportFilePath(job.UserId, job.JobID, quant)
	if fi, sErr := os.Stat(destPath); sErr == nil && fi.Size() > 0 {
		dlName := ggufExportFilename(job.FineTunedModel, job.JobID, quant)
		ticket := issueFineTuningDownloadTicket(job.UserId, job.JobID, destPath, dlName)
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data": gin.H{
				"status":       "ready",
				"quantization": quant,
				"size_bytes":   fi.Size(),
				"filename":     dlName,
				"download_url": fmt.Sprintf("/api/fine_tuning/download/%s?ticket=%s", url.PathEscape(job.JobID), url.QueryEscape(ticket)),
			},
		})
		return
	}

	if !checkFineTuningStorageCapHTTP(c, 512<<20, http.StatusOK) {
		return
	}

	stateKey := job.JobID + ":" + quant
	ggufExportMu.Lock()
	if cur, ok := ggufExportStates[stateKey]; ok && cur.Status == "converting" {
		copyCur := *cur
		ggufExportMu.Unlock()
		c.JSON(http.StatusOK, gin.H{"success": true, "data": copyCur})
		return
	}
	ggufExportStates[stateKey] = &ggufExportJobState{
		Quantization: quant,
		Status:       "converting",
		Progress:     5,
		Message:      fmt.Sprintf("Queued GGUF %s export...", quant),
		UpdatedAt:    time.Now().Unix(),
	}
	ggufExportMu.Unlock()

	go runGGUFExportAsync(job, quant)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": ggufExportJobState{
			Quantization: quant,
			Status:       "converting",
			Progress:     5,
			Message:      fmt.Sprintf("Started GGUF %s conversion...", quant),
			UpdatedAt:    time.Now().Unix(),
		},
	})
}

func runGGUFExportAsync(job *model.FineTuningJob, quant string) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
	defer cancel()

	baseURL := buildFineTuningServerBaseURL()
	if baseURL == "" {
		setGGUFExportState(job.JobID, quant, ggufExportJobState{
			Status:  "failed",
			Message: "ServerAddress must be configured in System Settings for GGUF conversion worker",
		})
		return
	}

	callbackToken := strings.TrimSpace(job.CallbackToken)
	if callbackToken == "" {
		callbackToken = common.GetUUID()
		_ = model.UpdateFineTuningJobStatus(job.JobID, map[string]any{"callback_token": callbackToken})
	}
	tok := url.QueryEscape(callbackToken)
	artifactURL := fmt.Sprintf("%s/api/deployments/fine_tuning/%s/artifact_download?token=%s", baseURL, job.JobID, tok)
	uploadChunkURL := fmt.Sprintf("%s/api/deployments/fine_tuning/%s/upload_chunk?token=%s", baseURL, job.JobID, tok)

	hfToken := ""
	if hfAcc, err := ResolveProviderAccount("huggingface", ""); err == nil && hfAcc != nil {
		hfToken = strings.TrimSpace(hfAcc.Token)
	}

	script := finetunescript.GenerateGGUFExportScript(finetunescript.GGUFExportConfig{
		JobID:          job.JobID,
		BaseModel:      job.Model,
		FineTunedModel: job.FineTunedModel,
		Method:         job.Method,
		Quantization:   quant,
		ArtifactURL:    artifactURL,
		UploadChunkURL: uploadChunkURL,
		CallbackToken:  callbackToken,
		HFToken:        hfToken,
	})

	candidates := resolveFineTuningCandidates("CPU", "")
	if len(candidates) == 0 {
		candidates = resolveFineTuningCandidates(job.GPU, job.Provider)
	}
	if len(candidates) == 0 {
		setGGUFExportState(job.JobID, quant, ggufExportJobState{
			Status:  "failed",
			Message: "No enabled compute provider account available for GGUF conversion",
		})
		return
	}

	destPath := ggufExportFilePath(job.UserId, job.JobID, quant)
	var lastErr error
	for _, cand := range candidates {
		if cand.Provider != "colab" {
			continue
		}
		acc := cand.Account
		tokVal, err := getValidColabAccessTokenForAccount(ctx, acc.ID)
		if err != nil {
			lastErr = err
			continue
		}
		client := newColabClient(tokVal)
		rt, err := client.CreateRuntimeWithOptions(cand.Accelerator, true)
		if err != nil {
			lastErr = err
			continue
		}
		proxyURL := strings.TrimSpace(rt.ConnectionInfo.URL)
		if proxyURL == "" {
			proxyURL = strings.TrimSpace(rt.ProxyURL)
		}
		proxyToken := rt.ConnectionInfo.Token
		func() {
			defer func() {
				if rt.Name != "" {
					_ = client.DeleteRuntime(rt.Name)
				}
			}()
			if err := client.UploadFile(proxyURL, proxyToken, "export_gguf.py", script); err != nil {
				lastErr = err
				return
			}
			kernelID, err := client.StartKernel(proxyURL, proxyToken)
			if err != nil {
				lastErr = err
				return
			}
			launch := `import subprocess, sys; subprocess.Popen([sys.executable, '-u', 'export_gguf.py'], start_new_session=True, stdin=subprocess.DEVNULL, stdout=open('gguf_stdout.log', 'w'), stderr=subprocess.STDOUT)`
			if err := client.ExecuteCode(proxyURL, proxyToken, kernelID, launch); err != nil {
				lastErr = err
				return
			}

			ticker := time.NewTicker(8 * time.Second)
			defer ticker.Stop()
			lastKA := time.Now()
			for {
				select {
				case <-ctx.Done():
					lastErr = ctx.Err()
					return
				case <-ticker.C:
					if time.Since(lastKA) >= 4*time.Minute {
						_ = client.KeepAliveKernel(rt.Name, proxyURL, proxyToken, kernelID)
						if newURL, newTok, rErr := client.RefreshRuntimeProxyToken(rt.Name); rErr == nil && newTok != "" {
							proxyToken = newTok
							if newURL != "" {
								proxyURL = newURL
							}
						}
						lastKA = time.Now()
					}
					if fi, sErr := os.Stat(destPath); sErr == nil && fi.Size() > 0 {
						setGGUFExportState(job.JobID, quant, ggufExportJobState{
							Status:    "ready",
							Progress:  100,
							Message:   fmt.Sprintf("GGUF %s export ready", quant),
							Filename:  ggufExportFilename(job.FineTunedModel, job.JobID, quant),
							SizeBytes: fi.Size(),
						})
						lastErr = nil
						return
					}
					if stTxt, rErr := client.ReadFile(proxyURL, proxyToken, "gguf_status.json"); rErr == nil && strings.TrimSpace(stTxt) != "" {
						var parsed ggufExportJobState
						if common.UnmarshalJsonStr(stTxt, &parsed) == nil {
							if parsed.Status == "failed" {
								lastErr = fmt.Errorf("%s", parsed.Message)
								setGGUFExportState(job.JobID, quant, parsed)
								return
							}
							if parsed.Status == "converting" {
								setGGUFExportState(job.JobID, quant, parsed)
							}
						}
					}
				}
			}
		}()
		if lastErr == nil {
			return
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("GGUF export requires an enabled Google Colab compute account")
	}
	setGGUFExportState(job.JobID, quant, ggufExportJobState{
		Status:  "failed",
		Message: lastErr.Error(),
	})
}
