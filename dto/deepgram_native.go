package dto

import (
	"net/http"

	"github.com/QuantumNous/new-api/relaykit/types"
)

// DeepgramNativeRequest is the host-side request state for the transparent
// Deepgram native transport. The original body is retained because binary
// audio must be replayed byte-for-byte and JSON requests may contain provider
// options that this gateway does not model.
type DeepgramNativeRequest struct {
	Model        string `json:"model,omitempty"`
	Text         string `json:"-"`
	Raw          []byte `json:"-"`
	ContentType  string `json:"-"`
	UpstreamPath string `json:"-"`
	WebSocket    bool   `json:"-"`
}

func (r *DeepgramNativeRequest) GetTokenCountMeta() *types.TokenCountMeta {
	meta := &types.TokenCountMeta{TokenType: types.TokenTypeTokenizer}
	if r != nil && r.Text != "" {
		meta.CombineText = r.Text
	}
	return meta
}

func (r *DeepgramNativeRequest) IsStream(_ *http.Request) bool {
	return r != nil && r.WebSocket
}

func (r *DeepgramNativeRequest) SetModelName(modelName string) {
	if r != nil {
		r.Model = modelName
	}
}
