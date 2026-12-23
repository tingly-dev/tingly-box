package request

import (
	"bytes"
	"encoding/json"
	"strings"

	"google.golang.org/genai"
)

// NormalizeSchemaTypes converts lowercase JSON Schema types to Google's uppercase format
// This recursively processes all schemas, including nested properties and array items
func NormalizeSchemaTypes(schema *genai.Schema) {
	if schema == nil {
		return
	}

	// Convert lowercase type string to Google's uppercase format
	if schema.Type != "" {
		upperType := strings.ToUpper(string(schema.Type))
		switch upperType {
		case "OBJECT":
			schema.Type = genai.TypeObject
		case "STRING":
			schema.Type = genai.TypeString
		case "NUMBER":
			schema.Type = genai.TypeNumber
		case "INTEGER":
			schema.Type = genai.TypeInteger
		case "BOOLEAN":
			schema.Type = genai.TypeBoolean
		case "ARRAY":
			schema.Type = genai.TypeArray
		case "NULL":
			schema.Type = genai.TypeNULL
		default:
			// Keep original if unknown
		}
	}

	// Recursively normalize nested property schemas
	for _, propSchema := range schema.Properties {
		NormalizeSchemaTypes(propSchema)
	}

	// Normalize array item schema
	if schema.Items != nil {
		NormalizeSchemaTypes(schema.Items)
	}

	// Normalize anyOf schemas
	for _, anyOfSchema := range schema.AnyOf {
		NormalizeSchemaTypes(anyOfSchema)
	}
}

// decodeGoogleJSONObject preserves JSON number precision when crossing SDK types.
func decodeGoogleJSONObject(raw []byte) map[string]any {
	if !json.Valid(raw) {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	return value
}

func googleToolResponse(text string) map[string]any {
	if value := decodeGoogleJSONObject([]byte(text)); value != nil {
		if len(value) == 0 {
			return map[string]any{"output": value}
		}
		return value
	}
	return map[string]any{"output": text}
}

func googleToolName(names map[string]string, id string) string {
	if name := names[id]; name != "" {
		return name
	}
	// Preserve compatibility for histories missing the preceding tool call.
	return id
}

// ConvertGooglePartsToString converts Google parts to a single string
func ConvertGooglePartsToString(parts []*genai.Part) string {
	var result strings.Builder
	for _, part := range parts {
		if part.Text != "" {
			result.WriteString(part.Text)
		}
	}
	return result.String()
}
