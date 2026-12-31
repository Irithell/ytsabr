package main

import (
	"flag"
	"fmt"
	"io"
	"runtime"
	"strings"

	"github.com/Irithell/ytsabr/internal/config"
)

// banner is the first part of the general help.
const banner = `
        _             _
  _   _| |_ ___  __ _| |__  _ __
 | | | | __/ __|/ _` + "`" + ` | '_ \| '__|
 | |_| | |_\__ \ (_| | |_) | |
  \__, |\__|___/\__,_|_.__/|_|
  |___/

ytsabr - YouTube Search & Download over SABR
Version: %s (%s/%s)
`

// command describes one command in the help and in the shell completions.
type command struct {
	name      string
	arguments string
	summary   string
	examples  []string
}

// commands lists every command in the order of the help.
var commands = []command{
	{"info", "[flags] <video>", "Describe a video, its formats, audio languages and subtitles", []string{
		"ytsabr info --pretty jNQXAC9IVRw",
	}},
	{"download", "[flags] [--search <text>] [<video | playlist>...]", "Download videos or audio", []string{
		"ytsabr download --max-height 720 --output-dir ./videos jNQXAC9IVRw",
		`ytsabr download --audio-only --search "linkin park numb"`,
		"ytsabr download --subtitles en,fr --embed-subtitles --container mkv kXYiU_JCYtU",
	}},
	{"subtitles", "[flags] --subtitles <codes | all> [--search <text>] [<video | playlist>...]", "Download only the subtitles", []string{
		"ytsabr subtitles --subtitles en,pt --auto-subtitles kXYiU_JCYtU",
	}},
	{"search", "[flags] <text>", "Search videos or playlists", []string{
		"ytsabr search --limit 5 --max-duration-seconds 600 linkin park numb",
		"ytsabr search --playlists linkin park",
	}},
	{"playlist", "[flags] <playlist>", "List the videos of a playlist", []string{
		"ytsabr playlist --limit 50 PL9LkJszkF_Z6bJ82689htd2wch-HVbzCO",
	}},
	{"worker", "[flags]", "Answer JSON requests, one per line, on stdin/stdout", []string{
		"ytsabr worker --concurrency 8",
		`echo '{"id":1,"op":"info","target":"jNQXAC9IVRw"}' | ytsabr worker`,
	}},
	{"doctor", "[flags]", "Check ffmpeg, the cache directory, the cookies and the clients", []string{
		"ytsabr doctor --pretty",
	}},
	{"completions", "<bash | zsh | fish>", "Print a shell completion script", []string{
		"source <(ytsabr completions bash)",
	}},
	{"version", "[flags]", "Print the version and the build as JSON", nil},
	{"help", "[<command>]", "Print this text, or the help of a command", []string{
		"ytsabr help download",
	}},
}

// writeHelp prints the general help.
func writeHelp(output io.Writer) error {
	var text strings.Builder
	fmt.Fprintf(&text, banner, version, runtime.GOOS, runtime.GOARCH)
	text.WriteString("\nUSAGE:\n    ytsabr <command> [flags] [arguments]\n\nCOMMANDS:\n")
	for _, command := range commands {
		fmt.Fprintf(&text, "    %-13s%s\n", command.name, command.summary)
	}
	text.WriteString("\nRun ytsabr <command> -h for the arguments, flags and examples of a command.\nCommon flags can also go before the command.\n")
	common, err := commonFlags()
	if err != nil {
		return err
	}
	writeFlags(&text, "COMMON FLAGS", common, nil)
	writeExamples(&text, []string{
		"ytsabr doctor", "ytsabr info jNQXAC9IVRw", commands[1].examples[0], commands[1].examples[1], "ytsabr worker --concurrency 8",
	})
	_, err = io.WriteString(output, text.String())
	return err
}

// writeCommandHelp prints the help of one command. The completion scripts read the names of its flags.
func writeCommandHelp(output io.Writer, name string, flags *flag.FlagSet) error {
	common, err := commonFlags()
	if err != nil {
		return err
	}
	var text strings.Builder
	for _, command := range commands {
		if command.name == name {
			fmt.Fprintf(&text, "%s\n\nUSAGE:\n    ytsabr %s %s\n", command.summary, name, command.arguments)
			writeFlags(&text, "FLAGS", flags, common)
			writeFlags(&text, "COMMON FLAGS", common, nil)
			writeExamples(&text, command.examples)
		}
	}
	_, err = io.WriteString(output, text.String())
	return err
}

// commonFlags returns the flags that every command accepts.
func commonFlags() (*flag.FlagSet, error) {
	flags := flag.NewFlagSet("ytsabr", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	_, err := config.Bind(flags)
	return flags, err
}

// writeFlags prints a titled list of flags with aligned descriptions, without the flags of another set.
// The usage of a flag with a value starts with the quoted name of the value.
func writeFlags(text *strings.Builder, title string, flags, without *flag.FlagSet) {
	var names, usages []string
	width := 0
	flags.VisitAll(func(entry *flag.Flag) {
		if without != nil && without.Lookup(entry.Name) != nil {
			return
		}
		value, usage := flag.UnquoteUsage(entry)
		name := "--" + entry.Name
		if value != "" {
			name += " <" + value + ">"
			usage = strings.TrimPrefix(entry.Usage, "`"+value+"` ")
		}
		if entry.DefValue != "" && entry.DefValue != "0" && entry.DefValue != "false" {
			usage += " (default: " + entry.DefValue + ")"
		}
		names, usages, width = append(names, name), append(usages, usage), max(width, len(name))
	})
	if len(names) == 0 {
		return
	}
	fmt.Fprintf(text, "\n%s:\n", title)
	for index, name := range names {
		fmt.Fprintf(text, "    %-*s  %s\n", width, name, usages[index])
	}
}

// writeExamples prints the examples of a help text.
func writeExamples(text *strings.Builder, examples []string) {
	if len(examples) > 0 {
		fmt.Fprintf(text, "\nEXAMPLES:\n    %s\n", strings.Join(examples, "\n    "))
	}
}
