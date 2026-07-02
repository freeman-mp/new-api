package gemini

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

const opencodeGeminiSignatureCacheMaxEntries = 10000

var opencodeGeminiSchemaAllowedFields = map[string]struct{}{
	"type":        {},
	"description": {},
	"enum":        {},
	"items":       {},
	"properties":  {},
	"required":    {},
	"format":      {},
	"nullable":    {},
	"minimum":     {},
	"maximum":     {},
	"minLength":   {},
	"maxLength":   {},
	"minItems":    {},
	"maxItems":    {},
}

type opencodeGeminiSignatureEntry struct {
	signature  json.RawMessage
	lastAccess int64
}

var opencodeGeminiSignatureCache = struct {
	sync.Mutex
	entries map[string]opencodeGeminiSignatureEntry
}{
	entries: make(map[string]opencodeGeminiSignatureEntry),
}

func opencodeGeminiCompatEnabled(info *relaycommon.RelayInfo) bool {
	return info != nil && info.ChannelMeta != nil && info.ChannelOtherSettings.OpencodeGeminiCompatEnabled
}

func preprocessOpencodeGeminiCompatRequest(info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) {
	if !opencodeGeminiCompatEnabled(info) || request == nil {
		return
	}

	if request.Tools != nil {
		parallel := false
		request.ParallelTooCalls = &parallel
		for idx := range request.Tools {
			if request.Tools[idx].Function.Parameters != nil {
				request.Tools[idx].Function.Parameters = sanitizeOpencodeGeminiSchema(request.Tools[idx].Function.Parameters)
			}
		}
	}

	sanitizeOpencodeGeminiResponseFormat(request)
	restoreOpencodeGeminiToolCallSignatures(info, request)
}

func sanitizeOpencodeGeminiResponseFormat(request *dto.GeneralOpenAIRequest) {
	if request.ResponseFormat == nil || len(request.ResponseFormat.JsonSchema) == 0 {
		return
	}

	var jsonSchema map[string]any
	if err := json.Unmarshal(request.ResponseFormat.JsonSchema, &jsonSchema); err != nil {
		return
	}
	schema, ok := jsonSchema["schema"]
	if !ok {
		return
	}
	jsonSchema["schema"] = sanitizeOpencodeGeminiSchema(schema)

	if encoded, err := json.Marshal(jsonSchema); err == nil {
		request.ResponseFormat.JsonSchema = encoded
	}
}

func sanitizeOpencodeGeminiSchema(schema any) any {
	schemaMap, ok := schema.(map[string]any)
	if !ok {
		return schema
	}

	if variant := pickOpencodeGeminiSchemaVariant(schemaMap); variant != nil {
		merged := copyStringAnyMap(variant)
		if description, ok := schemaMap["description"]; ok {
			if _, exists := merged["description"]; !exists {
				merged["description"] = description
			}
		}
		return sanitizeOpencodeGeminiSchema(merged)
	}

	out := make(map[string]any)
	for key, value := range schemaMap {
		if _, ok := opencodeGeminiSchemaAllowedFields[key]; !ok {
			continue
		}
		switch key {
		case "type":
			out["type"] = sanitizeOpencodeGeminiSchemaType(value, out)
		case "properties":
			if props, ok := value.(map[string]any); ok {
				cleanedProps := make(map[string]any, len(props))
				for name, child := range props {
					cleanedProps[name] = sanitizeOpencodeGeminiSchema(child)
				}
				out["properties"] = cleanedProps
			}
		case "items":
			out["items"] = sanitizeOpencodeGeminiSchema(value)
		default:
			out[key] = value
		}
	}

	if _, ok := out["type"]; !ok {
		if _, hasProps := out["properties"]; hasProps {
			out["type"] = "object"
		} else if _, hasItems := out["items"]; hasItems {
			out["type"] = "array"
		}
	}

	return out
}

func sanitizeOpencodeGeminiSchemaType(schemaType any, out map[string]any) any {
	types, ok := schemaType.([]any)
	if !ok {
		return schemaType
	}

	var chosen any
	for _, item := range types {
		if item == "null" {
			out["nullable"] = true
			continue
		}
		if chosen == nil && item != nil {
			chosen = item
		}
	}
	if chosen != nil {
		return chosen
	}
	return "string"
}

func pickOpencodeGeminiSchemaVariant(schema map[string]any) map[string]any {
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		rawVariants, ok := schema[key].([]any)
		if !ok || len(rawVariants) == 0 {
			continue
		}
		for _, raw := range rawVariants {
			variant, ok := raw.(map[string]any)
			if ok && variant["type"] != "null" {
				return variant
			}
		}
		if variant, ok := rawVariants[0].(map[string]any); ok {
			return variant
		}
	}
	return nil
}

func copyStringAnyMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func restoreOpencodeGeminiToolCallSignatures(info *relaycommon.RelayInfo, request *dto.GeneralOpenAIRequest) {
	for messageIdx := range request.Messages {
		if request.Messages[messageIdx].ToolCalls == nil {
			continue
		}

		toolCalls := request.Messages[messageIdx].ParseToolCalls()
		changed := false
		for callIdx := range toolCalls {
			if len(toolCalls[callIdx].Signature) > 0 || toolCalls[callIdx].ID == "" {
				continue
			}
			if signature, ok := loadOpencodeGeminiToolCallSignature(info, toolCalls[callIdx].ID); ok {
				toolCalls[callIdx].Signature = signature
				changed = true
			}
		}
		if changed {
			request.Messages[messageIdx].SetToolCalls(toolCalls)
		}
	}
}

func storeOpencodeGeminiToolCallSignaturesFromTextResponse(info *relaycommon.RelayInfo, response *dto.OpenAITextResponse) {
	if !opencodeGeminiCompatEnabled(info) || response == nil {
		return
	}
	for _, choice := range response.Choices {
		if choice.Message.ToolCalls == nil {
			continue
		}
		var toolCalls []dto.ToolCallResponse
		if err := json.Unmarshal(choice.Message.ToolCalls, &toolCalls); err != nil {
			continue
		}
		storeOpencodeGeminiToolCallSignatures(info, toolCalls)
	}
}

func storeOpencodeGeminiToolCallSignatures(info *relaycommon.RelayInfo, toolCalls []dto.ToolCallResponse) {
	if !opencodeGeminiCompatEnabled(info) {
		return
	}
	for _, toolCall := range toolCalls {
		storeOpencodeGeminiToolCallSignature(info, toolCall.ID, toolCall.Signature)
	}
}

func storeOpencodeGeminiToolCallSignature(info *relaycommon.RelayInfo, toolCallID string, signature json.RawMessage) {
	signature = normalizeOpencodeGeminiSignature(signature)
	if !opencodeGeminiCompatEnabled(info) || toolCallID == "" || len(signature) == 0 {
		return
	}

	key := opencodeGeminiSignatureCacheKey(info, toolCallID)
	now := time.Now().UnixNano()

	opencodeGeminiSignatureCache.Lock()
	defer opencodeGeminiSignatureCache.Unlock()

	opencodeGeminiSignatureCache.entries[key] = opencodeGeminiSignatureEntry{
		signature:  cloneRawMessage(signature),
		lastAccess: now,
	}
	if len(opencodeGeminiSignatureCache.entries) > opencodeGeminiSignatureCacheMaxEntries {
		pruneOpencodeGeminiSignatureCacheLocked()
	}
}

func loadOpencodeGeminiToolCallSignature(info *relaycommon.RelayInfo, toolCallID string) (json.RawMessage, bool) {
	if !opencodeGeminiCompatEnabled(info) || toolCallID == "" {
		return nil, false
	}

	key := opencodeGeminiSignatureCacheKey(info, toolCallID)

	opencodeGeminiSignatureCache.Lock()
	defer opencodeGeminiSignatureCache.Unlock()

	entry, ok := opencodeGeminiSignatureCache.entries[key]
	if !ok {
		return nil, false
	}
	entry.lastAccess = time.Now().UnixNano()
	opencodeGeminiSignatureCache.entries[key] = entry
	return cloneRawMessage(entry.signature), true
}

func opencodeGeminiSignatureCacheKey(info *relaycommon.RelayInfo, toolCallID string) string {
	if info == nil {
		return toolCallID
	}
	channelID := 0
	if info.ChannelMeta != nil {
		channelID = info.ChannelId
	}
	return fmt.Sprintf("%d:%d:%d:%s:%s", info.UserId, info.TokenId, channelID, info.OriginModelName, toolCallID)
}

func pruneOpencodeGeminiSignatureCacheLocked() {
	targetDeletes := opencodeGeminiSignatureCacheMaxEntries / 2
	deleted := 0
	for key := range opencodeGeminiSignatureCache.entries {
		delete(opencodeGeminiSignatureCache.entries, key)
		deleted++
		if deleted >= targetDeletes {
			return
		}
	}
}

func normalizeOpencodeGeminiSignature(signature json.RawMessage) json.RawMessage {
	signature = bytes.TrimSpace(signature)
	if len(signature) == 0 {
		return nil
	}
	if json.Valid(signature) {
		return cloneRawMessage(signature)
	}
	encoded, err := json.Marshal(string(signature))
	if err != nil {
		return nil
	}
	return encoded
}

func cloneRawMessage(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	out := make(json.RawMessage, len(raw))
	copy(out, raw)
	return out
}
