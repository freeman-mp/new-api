package zhipu_4v

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequestOpenAI2ZhipuPreservesGLMThinkingControls(t *testing.T) {
	stream := true
	maxCompletionTokens := uint(8192)
	thinking := json.RawMessage(`{"type":"enabled","effort":"max"}`)
	reasoning := json.RawMessage(`{"enabled":true}`)

	out := requestOpenAI2Zhipu(dto.GeneralOpenAIRequest{
		Model:               "glm-5.2",
		Stream:              &stream,
		StreamOptions:       &dto.StreamOptions{IncludeUsage: true},
		MaxCompletionTokens: &maxCompletionTokens,
		ReasoningEffort:     "max",
		Reasoning:           reasoning,
		THINKING:            thinking,
		Messages: []dto.Message{
			{Role: "user", Content: "solve it"},
		},
	})

	require.NotNil(t, out)
	assert.Equal(t, "glm-5.2", out.Model)
	assert.Equal(t, "max", out.ReasoningEffort)
	assert.Equal(t, &dto.StreamOptions{IncludeUsage: true}, out.StreamOptions)
	assert.Equal(t, maxCompletionTokens, *out.MaxTokens)
	assert.JSONEq(t, `{"type":"enabled","effort":"max"}`, string(out.THINKING))
	assert.JSONEq(t, `{"enabled":true}`, string(out.Reasoning))
}
