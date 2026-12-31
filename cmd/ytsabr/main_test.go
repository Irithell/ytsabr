package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Irithell/ytsabr/internal/config"
	"github.com/Irithell/ytsabr/internal/engine"
	"github.com/Irithell/ytsabr/internal/youtube"
)

// proxy receives the connections of the tests and never answers, so no request reaches YouTube.
var proxy net.Listener

// TestMain opens the proxy before the first request, because Go reads the proxy environment once.
func TestMain(m *testing.M) {
	var err error
	if proxy, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
		panic(err)
	}
	os.Setenv("HTTPS_PROXY", "http://"+proxy.Addr().String())
	os.Unsetenv("NO_PROXY")
	os.Unsetenv("no_proxy")
	os.Exit(m.Run())
}

// newEngine returns an engine that uses a temporary directory. The test binary takes the place of ffmpeg, which no test runs.
func newEngine(t *testing.T) *engine.Engine {
	t.Helper()
	e, err := engine.New(&config.Config{Account: "auto", CacheDir: t.TempDir(), FFmpeg: os.Args[0], Language: "en", Region: "US", Concurrency: 1, MaxMemory: 1})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestWorkerInvalid checks that invalid requests receive an answer with their identifier and do not stop the worker.
func TestWorkerInvalid(t *testing.T) {
	input := strings.Join([]string{
		`not json`, "", `{"id":1,"op":"other"}`, `{"id":"two","op":"search"}`, `{"id":3,"op":"info","target":"https://example.com"}`,
		`{"id":4,"op":"download","target":"jNQXAC9IVRw","max_height":0}`, `{"id":5,"op":"playlist","target":"jNQXAC9IVRw"}`,
		`{"id":6,"op":"search","query":"a","limit":0}`, `{"id":8,"op":"download","target":"jNQXAC9IVRw","query":"a"}`, `{"id":7,"op":"search","query":"` + strings.Repeat("a", maxLine) + `"}`,
	}, "\n")
	var output bytes.Buffer
	if !loop(newEngine(t), time.Second, nil, strings.NewReader(input), &output) {
		t.Error("worker reported a failure")
	}
	identifiers := map[string]bool{}
	for line := range strings.Lines(output.String()) {
		var result response
		if err := json.Unmarshal([]byte(line), &result); err != nil || result.OK || result.Error.Code != "ERR_INVALID_REQUEST" {
			t.Errorf("answer = %.200s, %v", line, err)
		}
		identifiers[string(result.ID)] = true
	}
	if len(identifiers) != 8 || !identifiers[`"two"`] || !identifiers["6"] {
		t.Errorf("identifiers = %v", identifiers)
	}
}

// TestWorkerSignal checks that a stop signal ends the worker while its input is open.
func TestWorkerSignal(t *testing.T) {
	input, writer := io.Pipe()
	defer writer.Close()
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt
	done := make(chan bool, 1)
	go func() { done <- loop(newEngine(t), time.Second, signals, input, io.Discard) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop")
	}
}

// TestWorkerCancel checks that a running and a waiting download stop without affecting the worker. The proxy holds the running one.
func TestWorkerCancel(t *testing.T) {
	directory := t.TempDir()
	input, requests := io.Pipe()
	answers, output := io.Pipe()
	go func() {
		loop(newEngine(t), time.Second, nil, input, output)
		output.Close()
	}()
	lines := bufio.NewScanner(answers)
	read := func() (id, result string) {
		if !lines.Scan() {
			t.Fatal("worker stopped")
		}
		var answer response
		if err := json.Unmarshal(lines.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		if answer.Error != nil {
			return string(answer.ID), string(answer.Error.Code)
		}
		data, _ := json.Marshal(answer.Data)
		return string(answer.ID), string(data)
	}
	for _, id := range []string{"1", `"two"`} {
		fmt.Fprintf(requests, `{"id":%s,"op":"download","target":"jNQXAC9IVRw","output_dir":%q}`+"\n", id, directory)
	}
	connection, err := proxy.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	for _, id := range []string{`"two"`, "1"} {
		fmt.Fprintf(requests, `{"id":"stop","op":"cancel","request_id":%s}`+"\n", id)
		got := map[string]string{}
		for range 2 {
			answered, result := read()
			got[answered] = result
		}
		if got[`"stop"`] != `{"canceled":true}` || got[id] != "ERR_CANCELED" {
			t.Errorf("answers after cancel of %s = %v", id, got)
		}
	}
	for request, want := range map[string]string{`"request_id":1`: `{"canceled":false}`, `"limit":1`: "ERR_INVALID_REQUEST"} {
		fmt.Fprintf(requests, `{"id":3,"op":"cancel",%s}`+"\n", request)
		if _, got := read(); got != want {
			t.Errorf("cancel with %s = %s, want %s", request, got, want)
		}
	}
	requests.Close()
	if lines.Scan() {
		t.Errorf("unexpected answer %s", lines.Text())
	}
	if files, _ := os.ReadDir(directory); len(files) != 0 {
		t.Errorf("%d files stayed in the directory", len(files))
	}
}

// TestPretty checks that only short innermost values share a line and that the document stays the same.
func TestPretty(t *testing.T) {
	value := map[string]any{"empty": []int{}, "list": []map[string]any{{"a": "x, {", "b": 1}, {"a": strings.Repeat("y", maxWidth), "b": 2}}, "words": []string{"p", "q"}}
	var plain, pretty bytes.Buffer
	if write(&plain, value, false) != nil || write(&pretty, value, true) != nil {
		t.Fatal("write failed")
	}
	var again bytes.Buffer
	if err := json.Compact(&again, pretty.Bytes()); err != nil || again.String()+"\n" != plain.String() && again.String() != plain.String() {
		t.Errorf("pretty output changed the document: %s, %v", again.String(), err)
	}
	for _, line := range []string{`    {"a": "x, {", "b": 1},`, `  "words": ["p", "q"]`, `      "b": 2`, `  "empty": [],`} {
		if !strings.Contains(pretty.String(), line+"\n") {
			t.Errorf("line %q is missing in %s", line, pretty.String())
		}
	}
	if strings.Count(plain.String(), "\n") != 1 {
		t.Errorf("default output has more than one line: %s", plain.String())
	}
}

// TestStdoutInvalid checks that an invalid request writes its answer apart from the file.
func TestStdoutInvalid(t *testing.T) {
	t.Setenv("YTSABR_CACHE_DIR", t.TempDir())
	for _, arguments := range [][]string{
		{"--stdout"}, {"--stdout", "jNQXAC9IVRw", "kXYiU_JCYtU"}, {"--stdout", "--reuse", "jNQXAC9IVRw"}, {"--stdout", "--subtitles", "en", "jNQXAC9IVRw"}, {"--stdout", "--limit", "a"},
	} {
		var output, messages bytes.Buffer
		if run("download", arguments, nil, &output, &messages) || output.Len() > 0 || !strings.Contains(messages.String(), "ERR_INVALID_REQUEST") {
			t.Errorf("%v wrote %q and %q", arguments, output.String(), messages.String())
		}
	}
}

// TestParse checks flags after arguments and identifiers that start with a hyphen.
func TestParse(t *testing.T) {
	for line, want := range map[string]string{
		"a --limit 5 b":           "[a b] 5",
		"--limit 5 -- --b -c":     "[--b -c] 5",
		"-IE6re6Z29c --limit 5":   "[-IE6re6Z29c] 5",
		"--limit 5 -IE6re6Z29c b": "[-IE6re6Z29c b] 5",
		"":                        "[] 1",
		"a --other":               "flag provided but not defined: -other",
		"a --limitations":         "flag provided but not defined: -limitations",
		"--limit -IE6re6Z29c":     `invalid value "-IE6re6Z29c" for flag -limit: parse error`,
	} {
		flags := flag.NewFlagSet("test", flag.ContinueOnError)
		flags.SetOutput(io.Discard)
		limit := flags.Int("limit", 1, "")
		values, err := parse(flags, strings.Fields(line))
		got := fmt.Sprint(values, *limit)
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("parse(%q) = %s, want %s", line, got, want)
		}
	}
}

// TestReadRequest checks the messages of invalid lines and that the identifier is kept.
func TestReadRequest(t *testing.T) {
	for line, want := range map[string]string{
		`{"id":7,"op":"info"}`:      "7 <nil>",
		`{"limit":"5","id":7}`:      "7 ERR_INVALID_REQUEST: field limit does not accept a value of type string",
		`{"max_heigth":144,"id":7}`: `7 ERR_INVALID_REQUEST: unknown field "max_heigth"`,
		`{"id":7,"subtitles":"pt"}`: "7 ERR_INVALID_REQUEST: field subtitles does not accept a value of type string",
		`[1]`:                       " ERR_INVALID_REQUEST: request is not a JSON object",
		`{"id":7`:                   " ERR_INVALID_REQUEST: request is not valid JSON",
		`{"id":7} {"id":8}`:         " ERR_INVALID_REQUEST: request is not valid JSON",
	} {
		r, err := readRequest([]byte(line))
		if got := fmt.Sprint(string(r.ID), " ", err); got != want {
			t.Errorf("readRequest(%s) = %s, want %s", line, got, want)
		}
	}
}

// TestWithinDuration checks the limit and videos without a known duration.
func TestWithinDuration(t *testing.T) {
	for _, test := range []struct {
		seconds, limit int
		want           bool
	}{{600, 600, true}, {601, 600, false}, {0, 600, false}, {0, 0, true}, {9000, 0, true}} {
		if got := withinDuration(youtube.Video{DurationSeconds: test.seconds}, test.limit); got != test.want {
			t.Errorf("duration %d with limit %d = %t", test.seconds, test.limit, got)
		}
	}
}

// TestHoist checks common flags before the command, their errors and the short forms of help and version.
func TestHoist(t *testing.T) {
	for line, want := range map[string]string{
		"info a --pretty":                 "info a --pretty",
		"--pretty --concurrency 2 info a": "info --pretty --concurrency 2 a",
		"":                                "help",
		"-h":                              "help",
		"--pretty --help":                 "help",
		"help download":                   "download -h",
		"help":                            "help",
		"--version":                       "version",
		"-v":                              "version",
		"--pretty":                        "ERR_INVALID_REQUEST: command is empty",
		"--max-height 720 download a":     "ERR_INVALID_REQUEST: flag --max-height is unknown",
	} {
		got, err := hoist(strings.Fields(line))
		result := strings.Join(got, " ")
		if err != nil {
			result = err.Error()
		}
		if result != want {
			t.Errorf("hoist(%q) = %s, want %s", line, result, want)
		}
	}
}

// TestCompletions checks that every script offers every command, and that the flags are printed in the form the scripts read.
func TestCompletions(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		var output bytes.Buffer
		if !run("completions", []string{shell}, nil, &output, io.Discard) || strings.Contains(output.String(), "%!") {
			t.Errorf("%s script = %s", shell, output.String())
		}
		for _, command := range commands {
			if !strings.Contains(output.String(), command.name) {
				t.Errorf("%s script does not offer %s", shell, command.name)
			}
		}
	}
	for _, arguments := range [][]string{{}, {"tcsh"}, {"bash", "zsh"}} {
		var output bytes.Buffer
		if run("completions", arguments, nil, &output, io.Discard) || !strings.Contains(output.String(), "ERR_INVALID_REQUEST") {
			t.Errorf("completions %v printed %s", arguments, output.String())
		}
	}
}

// TestHelp checks that every command has a help text with its flags in the form that the completion scripts read.
func TestHelp(t *testing.T) {
	for _, command := range commands {
		var output bytes.Buffer
		if !run(command.name, []string{"-h"}, nil, &output, io.Discard) || !strings.Contains(output.String(), "    ytsabr "+command.name+" ") {
			t.Errorf("help of %s = %s", command.name, output.String())
		}
		if command.name == "download" && (strings.Count(output.String(), "\n    --max-height <pixels> ") != 1 || strings.Count(output.String(), "--pretty") != 1) {
			t.Errorf("flags of download = %s", output.String())
		}
	}
	for _, name := range []string{"YTSABR_COOKIES_PATH", "YTSABR_CACHE_DIR", "YTSABR_CLIENTS_PATH", "YTSABR_FFMPEG_PATH"} {
		t.Setenv(name, "/personal/path")
	}
	var output bytes.Buffer
	if !run("help", nil, nil, &output, io.Discard) || !strings.Contains(output.String(), "--shutdown-timeout-ms <ms>") || strings.Contains(output.String(), "/personal") {
		t.Errorf("help = %s", output.String())
	}
}

// TestFlagErrors checks the messages of wrong flags.
func TestFlagErrors(t *testing.T) {
	for line, want := range map[string]string{
		"--other a":         "flag --other is unknown",
		"-other a":          "flag --other is unknown",
		"--limit x a":       `flag --limit does not accept \"x\"`,
		"--concurrency x a": `flag --concurrency does not accept \"x\"`,
		"--pretty=2 a":      `flag --pretty does not accept \"2\"`,
		"a --limit":         "flag --limit has no value",
	} {
		var output bytes.Buffer
		if run("search", strings.Fields(line), nil, &output, io.Discard) || !strings.Contains(output.String(), `"ERR_INVALID_REQUEST","message":"`+want+`"`) {
			t.Errorf("search %s printed %s", line, output.String())
		}
	}
}

// TestRunInvalid checks the answer and the status of invalid commands.
func TestRunInvalid(t *testing.T) {
	t.Setenv("YTSABR_CACHE_DIR", t.TempDir())
	for _, arguments := range [][]string{
		{"other"}, {"info"}, {"info", "a", "b"}, {"download"}, {"download", "--container", "avi", "jNQXAC9IVRw"}, {"download", "--name", "{x}", "jNQXAC9IVRw"},
		{"download", "--embed-subtitles", "jNQXAC9IVRw"}, {"search", "--limit", "0", "a"}, {"info", "--missing"}, {"info", "--account", "always", "jNQXAC9IVRw"},
		{"download", "--overwrite", "--reuse", "jNQXAC9IVRw"}, {"download", "--max-memory-mb", "0", "jNQXAC9IVRw"},
		{"doctor", "a"}, {"info", ""}, {"search", "--max-duration-seconds", "-1", "a"}, {"search", "--playlists", "--max-duration-seconds", "9", "a"},
	} {
		var output bytes.Buffer
		if run(arguments[0], arguments[1:], nil, &output, io.Discard) {
			t.Errorf("%v succeeded", arguments)
		}
		var result response
		if err := json.Unmarshal(output.Bytes(), &result); err != nil || result.Error == nil || !strings.HasPrefix(string(result.Error.Code), "ERR_INVALID") {
			t.Errorf("%v printed %s", arguments, output.String())
		}
	}
}
