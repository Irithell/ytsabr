package media

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Irithell/ytsabr/internal/errors"
	"github.com/Irithell/ytsabr/internal/youtube"
)

// maxName is the length limit of a file name in bytes, which leaves space for language and extension.
const maxName = 200

var (
	placeholder  = regexp.MustCompile(`\{[^{}]*\}`)
	reservedName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)
)

// names returns the values of the placeholders of a name template.
func names(video youtube.Video, selection *Selection) map[string]string {
	values := map[string]string{"{id}": video.ID, "{title}": video.Title, "{author}": video.Author, "{language}": "", "{height}": ""}
	if selection != nil {
		values["{language}"], _ = selection.Audio.Language()
		if selection.Video != nil {
			values["{height}"] = strconv.Itoa(Height(*selection.Video))
		}
	}
	return values
}

// ValidateName checks the placeholders of a name template.
func ValidateName(template string) error {
	if strings.TrimSpace(template) == "" {
		return errors.New(errors.InvalidRequest, "name is empty")
	}
	known := names(youtube.Video{}, nil)
	for _, name := range placeholder.FindAllString(template, -1) {
		if _, ok := known[name]; !ok {
			return errors.New(errors.InvalidRequest, "name placeholder %s is unknown", name)
		}
	}
	return nil
}

// FileName fills a name template and returns a name without extension that is valid on every system.
func FileName(template string, video youtube.Video, selection *Selection) string {
	values := names(video, selection)
	name := placeholder.ReplaceAllStringFunc(template, func(name string) string { return values[name] })
	name = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`/\:*?"<>|`, r):
			return '_'
		case unicode.IsControl(r) || r == utf8.RuneError:
			return -1
		}
		return r
	}, name)
	for len(name) > maxName {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	name = strings.TrimLeft(strings.Trim(name, " "), ".")
	name = strings.TrimRight(name, " .")
	if name == "" || reservedName.MatchString(name) {
		name = "_" + name
	}
	return name
}
