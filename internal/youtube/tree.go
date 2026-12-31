package youtube

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// dig follows object keys and list positions and returns nil when one is missing.
func dig(node any, path ...any) any {
	for _, step := range path {
		switch step := step.(type) {
		case string:
			object, _ := node.(map[string]any)
			node = object[step]
		case int:
			list, _ := node.([]any)
			if step >= len(list) {
				return nil
			}
			node = list[step]
		}
	}
	return node
}

// collect returns every value stored under a key, in document order for lists. It does not search inside a match.
func collect(node any, key string) (found []any) {
	switch node := node.(type) {
	case []any:
		for _, item := range node {
			found = append(found, collect(item, key)...)
		}
	case map[string]any:
		if match, ok := node[key]; ok {
			return []any{match}
		}
		for _, name := range slices.Sorted(maps.Keys(node)) {
			found = append(found, collect(node[name], key)...)
		}
	}
	return found
}

// text returns a string node or the content of the text objects used by YouTube.
func text(node any) string {
	switch node := node.(type) {
	case string:
		return node
	case map[string]any:
		for _, key := range []string{"simpleText", "content"} {
			if value, ok := node[key].(string); ok {
				return value
			}
		}
		runs, _ := node["runs"].([]any)
		var result strings.Builder
		for _, run := range runs {
			result.WriteString(text(dig(run, "text")))
		}
		return result.String()
	}
	return ""
}

// lastURL returns the address of the last image, which is the largest one.
func lastURL(images any) string {
	list, _ := images.([]any)
	if len(list) == 0 {
		return ""
	}
	return text(dig(list[len(list)-1], "url"))
}

var clock = regexp.MustCompile(`^(\d+:)?\d{1,2}:\d{2}$`)

// seconds converts a duration such as 1:02:03. Other texts return zero.
func seconds(value string) (total int) {
	value = strings.ReplaceAll(value, ",", "")
	if !clock.MatchString(value) {
		return 0
	}
	for part := range strings.SplitSeq(value, ":") {
		number, err := strconv.Atoi(part)
		if err != nil {
			return 0
		}
		total = total*60 + number
	}
	return total
}
