package dynamic

import (
	"bytes"
	"encoding/json"
	"regexp"
)

var placeholderPattern = regexp.MustCompile(`\{\{([a-zA-Z][a-zA-Z0-9_]*)\}\}`)

// numericFields are the content and answer key fields that hold numbers.
// A placeholder on its own there becomes a JSON number. Everywhere else
// (labels, ids, words) the result stays a string.
var numericFields = map[string]bool{
	"value": true, "tolerance": true, "min": true, "max": true, "step": true,
}

// Placeholders returns the names used as {{name}} in text.
func Placeholders(text string) []string {
	var names []string
	for _, match := range placeholderPattern.FindAllStringSubmatch(text, -1) {
		names = append(names, match[1])
	}
	return names
}

// RenderText replaces every {{name}} that values knows about. Others are
// left alone: fill_blank templates use the same syntax for their blanks.
func RenderText(text string, values Values) string {
	return placeholderPattern.ReplaceAllStringFunc(text, func(match string) string {
		if v, ok := values[match[2:len(match)-2]]; ok {
			return v
		}
		return match
	})
}

// RenderJSON applies RenderText to every string inside a JSON document,
// leaving object keys as they are.
func RenderJSON(raw []byte, values Values) (json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	// Keeps numbers exactly as written, instead of going through float64.
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	return json.Marshal(renderNode(document, "", values))
}

func renderNode(node any, field string, values Values) any {
	switch n := node.(type) {
	case map[string]any:
		for key, child := range n {
			n[key] = renderNode(child, key, values)
		}
		return n
	case []any:
		for i, child := range n {
			n[i] = renderNode(child, field, values)
		}
		return n
	case string:
		if numericFields[field] {
			if m := placeholderPattern.FindStringSubmatch(n); m != nil && m[0] == n {
				if v, ok := values[m[1]]; ok {
					return json.Number(v)
				}
			}
		}
		return RenderText(n, values)
	default:
		return node
	}
}
