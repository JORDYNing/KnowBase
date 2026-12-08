package parity

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/JORDYNing/KnowBase/internal/models/asr"
	"github.com/JORDYNing/KnowBase/internal/models/chat"
	"github.com/JORDYNing/KnowBase/internal/models/embedding"
	"github.com/JORDYNing/KnowBase/internal/models/rerank"
	modelruntime "github.com/JORDYNing/KnowBase/internal/models/runtime"
	"github.com/JORDYNing/KnowBase/internal/models/vlm"
	"github.com/JORDYNing/KnowBase/internal/types"
	"github.com/stretchr/testify/require"
)

// Removed integrations must fail before constructing a usable client, regardless
// of the row's model type, while leaving the stored row available for management.
func TestUnknownProviderCannotSendRequests(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer server.Close()
	const provider = "retired-cloud-provider"
	cases := map[string]func() error{
		"chat": func() error {
			_, err := chat.NewChat(&chat.ChatConfig{Source: types.ModelSourceRemote, Provider: provider, ModelName: "model", BaseURL: server.URL}, nil)
			return err
		},
		"embedding": func() error {
			_, err := embedding.NewEmbedder(embedding.Config{Source: types.ModelSourceRemote, Provider: provider, ModelName: "model", BaseURL: server.URL}, nil, nil)
			return err
		},
		"rerank": func() error {
			_, err := rerank.NewReranker(&rerank.RerankerConfig{Provider: provider, ModelName: "model", BaseURL: server.URL})
			return err
		},
		"vlm": func() error {
			_, err := vlm.NewVLM(&vlm.Config{Source: types.ModelSourceRemote, Provider: provider, ModelName: "model", BaseURL: server.URL}, nil)
			return err
		},
		"asr": func() error {
			_, err := asr.NewASR(&asr.Config{Source: types.ModelSourceRemote, Provider: provider, ModelName: "model", BaseURL: server.URL})
			return err
		},
	}
	for name, construct := range cases {
		t.Run(name, func(t *testing.T) {
			err := construct()
			require.Error(t, err)
			var unavailable *modelruntime.ProviderUnavailableError
			require.ErrorAs(t, err, &unavailable)
		})
	}
	require.Zero(t, calls.Load(), "unavailable provider must not make an upstream request")
}
