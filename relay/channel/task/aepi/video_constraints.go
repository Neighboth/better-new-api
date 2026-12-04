/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package aepi

import (
	"strconv"
	"strings"

	relaycommon "github.com/QuantumNous/new-api/relay/common"

	taskdto "github.com/QuantumNous/new-api/dto"
)

// normalizeAndValidateVideoRequest fills the aspect and the resolution of a
// video task request from the catalog of the model and coerces unsupported
// values back to the first supported one. It runs before the request is
// billed, so a misconfigured request still renders instead of failing with an
// opaque 422 halfway through.
//
// When the catalog of the model is known, an empty aspect or an empty
// resolution is filled with the first supported one: the provider default
// ("auto") is rejected by the Veo family, and the request used to fail with
// "Aepi generation failed: Unexpected status code: 422".
func normalizeAndValidateVideoRequest(req *relaycommon.TaskSubmitReq, modelName string) *taskdto.TaskError {
	ratio := strings.TrimSpace(strings.ToLower(req.Ratio))
	quality := strings.TrimSpace(strings.ToLower(req.Quality))
	modelName = strings.ToLower(strings.TrimSpace(modelName))
	if modelName == "" {
		modelName = strings.ToLower(strings.TrimSpace(req.Model))
	}

	if entry, known := videoModelConstraints[modelName]; known {
		if ratio == "" && len(entry.Aspects) > 0 {
			ratio = entry.Aspects[0]
		}
		if ratio != "" && len(entry.Aspects) > 0 && !constraintContains(entry.Aspects, ratio) {
			// Fall back safely to first supported aspect ratio instead of rejecting
			ratio = entry.Aspects[0]
		}
		if quality == "" && len(entry.RenderRes) > 0 {
			quality = entry.RenderRes[0]
		}
		if quality != "" && len(entry.RenderRes) > 0 && !constraintContains(entry.RenderRes, quality) {
			// Fall back safely to first supported resolution instead of rejecting
			quality = entry.RenderRes[0]
		}
		if entry.MinDur > 0 && entry.MaxDur > 0 {
			// The catalog carries a duration range per model; clamp into it instead of
			// letting the provider reject the request with an opaque 422. The metadata
			// duration override is clamped the same way in convertToAepiJobRequest.
			dur := req.Duration
			if dur <= 0 && req.Seconds != "" {
				if s, err := strconv.Atoi(strings.TrimSpace(req.Seconds)); err == nil {
					dur = s
				}
			}
			if dur > entry.MaxDur {
				dur = entry.MaxDur
			} else if dur > 0 && dur < entry.MinDur {
				dur = entry.MinDur
			}
			if dur > 0 {
				req.Duration = dur
				req.Seconds = strconv.Itoa(dur)
			}
		}
	}

	req.Ratio = ratio
	req.Quality = quality
	return nil
}
