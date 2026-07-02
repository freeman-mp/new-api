package gemini

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPreprocessOpencodeGeminiCompatRequestSanitizesSchemas(t *testing.T) {
	info := testOpencodeGeminiCompatInfo(t)
	request := &dto.GeneralOpenAIRequest{
		Tools: []dto.ToolCallRequest{
			{
				Type: "function",
				Function: dto.FunctionRequest{
					Name: "lookup",
					Parameters: map[string]any{
						"title":                "ignored",
						"type":                 "object",
						"additionalProperties": false,
						"properties": map[string]any{
							"query": map[string]any{
								"type":        []any{"string", "null"},
								"description": "search query",
								"default":     "ignored",
							},
							"mode": map[string]any{
								"description": "lookup mode",
								"anyOf": []any{
									map[string]any{"type": "null"},
									map[string]any{"type": "string", "enum": []any{"fast", "deep"}},
								},
							},
						},
						"required": []any{"query"},
					},
				},
			},
		},
		ResponseFormat: &dto.ResponseFormat{
			Type: "json_schema",
			JsonSchema: mustRawJSON(t, map[string]any{
				"name": "result",
				"schema": map[string]any{
					"$schema": "https://json-schema.org/draft/2020-12/schema",
					"oneOf": []any{
						map[string]any{"type": "object", "properties": map[string]any{
							"ok": map[string]any{"type": "boolean", "default": true},
						}},
					},
				},
			}),
		},
	}

	preprocessOpencodeGeminiCompatRequest(info, request)

	require.NotNil(t, request.ParallelTooCalls)
	assert.False(t, *request.ParallelTooCalls)

	params, ok := request.Tools[0].Function.Parameters.(map[string]any)
	require.True(t, ok)
	assert.NotContains(t, params, "title")
	assert.NotContains(t, params, "additionalProperties")

	props, ok := params["properties"].(map[string]any)
	require.True(t, ok)
	query, ok := props["query"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "string", query["type"])
	assert.Equal(t, true, query["nullable"])
	assert.NotContains(t, query, "default")

	mode, ok := props["mode"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "string", mode["type"])
	assert.Equal(t, "lookup mode", mode["description"])
	assert.NotContains(t, mode, "anyOf")

	assert.Equal(t, "object", gjson.GetBytes(request.ResponseFormat.JsonSchema, "schema.type").String())
	assert.False(t, gjson.GetBytes(request.ResponseFormat.JsonSchema, "schema.$schema").Exists())
	assert.False(t, gjson.GetBytes(request.ResponseFormat.JsonSchema, "schema.properties.ok.default").Exists())
}

func TestOpencodeGeminiCompatRestoresCachedSignature(t *testing.T) {
	info := testOpencodeGeminiCompatInfo(t)
	storeOpencodeGeminiToolCallSignature(info, "call_restore", json.RawMessage(`"sig-restore"`))

	message := dto.Message{Role: "assistant", Content: ""}
	message.SetToolCalls([]dto.ToolCallRequest{
		{
			ID:   "call_restore",
			Type: "function",
			Function: dto.FunctionRequest{
				Name:      "lookup",
				Arguments: `{"q":"x"}`,
			},
		},
	})
	request := &dto.GeneralOpenAIRequest{
		Messages: []dto.Message{message},
	}

	preprocessOpencodeGeminiCompatRequest(info, request)

	toolCalls := request.Messages[0].ParseToolCalls()
	require.Len(t, toolCalls, 1)
	assert.JSONEq(t, `"sig-restore"`, string(toolCalls[0].Signature))
}

func TestConvertOpenAIRequestUsesToolCallSignature(t *testing.T) {
	info := testOpencodeGeminiCompatInfo(t)
	message := dto.Message{Role: "assistant", Content: ""}
	message.SetToolCalls([]dto.ToolCallRequest{
		{
			ID:        "call_signed",
			Type:      "function",
			Signature: json.RawMessage(`"sig-direct"`),
			Function: dto.FunctionRequest{
				Name:      "lookup",
				Arguments: `{"q":"x"}`,
			},
		},
	})

	converted, err := (&Adaptor{}).ConvertOpenAIRequest(nil, info, &dto.GeneralOpenAIRequest{
		Model:    "gemini-test",
		Messages: []dto.Message{message},
	})
	require.NoError(t, err)
	geminiRequest, ok := converted.(*dto.GeminiChatRequest)
	require.True(t, ok)
	require.Len(t, geminiRequest.Contents, 1)
	require.Len(t, geminiRequest.Contents[0].Parts, 1)

	part := geminiRequest.Contents[0].Parts[0]
	require.NotNil(t, part.FunctionCall)
	assert.JSONEq(t, `"sig-direct"`, string(part.ThoughtSignature))
}

func TestResponseToolCallCarriesThoughtSignature(t *testing.T) {
	toolCall := getResponseToolCall(&dto.GeminiPart{
		FunctionCall: &dto.FunctionCall{
			FunctionName: "lookup",
			Arguments:    map[string]any{"q": "x"},
		},
		ThoughtSignature: json.RawMessage(`"sig-response"`),
	})

	require.NotNil(t, toolCall)
	assert.NotEmpty(t, toolCall.ID)
	assert.JSONEq(t, `"sig-response"`, string(toolCall.Signature))
}

func testOpencodeGeminiCompatInfo(t *testing.T) *relaycommon.RelayInfo {
	t.Helper()
	return &relaycommon.RelayInfo{
		UserId:          101,
		TokenId:         202,
		OriginModelName: "gemini-test-" + t.Name(),
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeGemini,
			ChannelId:         303,
			UpstreamModelName: "gemini-test",
			ChannelOtherSettings: dto.ChannelOtherSettings{
				OpencodeGeminiCompatEnabled: true,
			},
		},
	}
}

func mustRawJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}
