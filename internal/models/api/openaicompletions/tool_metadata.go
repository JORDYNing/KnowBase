package openaicompletions

// toolCallExtraFields includes the extension envelope used by OpenAI-compatible
// gateways regardless of the configured provider. In particular, Gemini tool
// signatures must survive a generic gateway's response and the next request.
// Explicit vendor extensions remain supported, but cannot shadow call identity
// or executable function arguments.
func toolCallExtraFields(configured []string) []string {
	fields := []string{"extra_content"}
	seen := map[string]bool{"extra_content": true}
	for _, field := range configured {
		switch field {
		case "", "id", "type", "function", "index":
			continue
		}
		if !seen[field] {
			fields = append(fields, field)
			seen[field] = true
		}
	}
	return fields
}
