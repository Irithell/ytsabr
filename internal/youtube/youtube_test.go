package youtube

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Irithell/ytsabr/internal/errors"
)

// TestParseTarget checks identifiers, addresses and texts that are not targets.
func TestParseTarget(t *testing.T) {
	const video, list = "jNQXAC9IVRw", "PL9LkJszkF_Z6bJ82689htd2wch-HVbzCO"
	for target, want := range map[string][2]string{
		video: {video}, list: {"", list}, "-NQXAC9IVR_": {"-NQXAC9IVR_"},
		"https://www.youtube.com/watch?v=" + video + "&list=" + list: {video},
		"youtu.be/" + video + "?t=3":                                 {video},
		"https://m.youtube.com/shorts/" + video:                      {video},
		"https://www.youtube.com/live/" + video + "?feature=share":   {video},
		"https://music.youtube.com/playlist?list=" + list:            {"", list},
	} {
		videoID, playlistID, err := ParseTarget(target)
		if err != nil || [2]string{videoID, playlistID} != want {
			t.Errorf("ParseTarget(%q) = %q, %q, %v", target, videoID, playlistID, err)
		}
	}
	for _, target := range []string{"", "hello world", "https://example.com/watch?v=" + video, "https://notyoutube.com/watch?v=" + video, "https://www.youtube.com/", "https://www.youtube.com/watch?v=../../etc"} {
		if _, _, err := ParseTarget(target); !errors.Is(err, errors.InvalidRequest) {
			t.Errorf("ParseTarget(%q) error = %v", target, err)
		}
	}
}

// TestAccount checks the cookies that are read and the signature of a request.
func TestAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies.txt")
	content := "# Netscape HTTP Cookie File\n" +
		".youtube.com\tTRUE\t/\tTRUE\t0\tSAPISID\tsecret\r\n" +
		"#HttpOnly_.youtube.com\tTRUE\t/\tTRUE\t99999999999\tHSID\tvalue\n" +
		".youtube.com\tTRUE\t/\tTRUE\t1\tEXPIRED\told\n" +
		".google.com\tTRUE\t/\tTRUE\t0\tNID\tother\n" +
		"notyoutube.com\tTRUE\t/\tTRUE\t0\tBAD\tother\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	account, err := LoadAccount(path)
	if err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, origin, nil)
	account.sign(request, time.Unix(1700000000, 0))
	if got := request.Header.Get("Cookie"); got != "SAPISID=secret; HSID=value" {
		t.Errorf("cookies = %q", got)
	}
	// SHA-1 of "1700000000 secret https://www.youtube.com".
	if got := request.Header.Get("Authorization"); got != "SAPISIDHASH 1700000000_8826f35e8fadc232ceb4c889bdb7a3a586eb7379" {
		t.Errorf("authorization = %q", got)
	}
	if err := os.WriteFile(path, []byte(".youtube.com\tTRUE\t/\tTRUE\t0\tPREF\tx\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAccount(path); !errors.Is(err, errors.CookiesInvalid) {
		t.Errorf("file without session: error = %v", err)
	}
}

// TestAccountHost checks that cookies never go to another host.
func TestAccountHost(t *testing.T) {
	api := New(&Clients{}, "en", "US", t.TempDir(), &Account{cookies: "secret"})
	for _, address := range []string{"https://example.com/", "http://www.youtube.com/", "https://www.youtube.com.example.com/"} {
		if _, err := api.get(t.Context(), address, "", Access{Account: true}); !errors.Is(err, errors.ResponseInvalid) {
			t.Errorf("get(%q) error = %v", address, err)
		}
	}
}

// TestLoadClients checks partial changes of the file and the errors of invalid ones.
func TestLoadClients(t *testing.T) {
	load := func(content string) (*Clients, error) {
		path := filepath.Join(t.TempDir(), "clients.json")
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadClients(path)
	}
	builtin, err := LoadClients("")
	if err != nil {
		t.Fatal(err)
	}
	changed, err := load(`{"anonymous":{"version":"9.9","context":{"androidSdkVersion":36}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Anonymous.Version != "9.9" || changed.Anonymous.Name != builtin.Anonymous.Name || changed.Account.Version != builtin.Account.Version {
		t.Errorf("changed clients = %v", changed.Versions())
	}
	if client := changed.Anonymous.context("pt", "BR", "visitor"); client["androidSdkVersion"] != 36.0 || client["clientVersion"] != "9.9" || client["hl"] != "pt" || client["visitorData"] != "visitor" {
		t.Errorf("context = %v", client)
	}
	for content, want := range map[string]string{
		`{"other":{}}`: `unknown field "other"`, `{"anonymous":{"verson":"1"}}`: `unknown field "verson"`, `{"account":{"id":0}}`: "account has an empty", `{`: "clients file:",
	} {
		if _, err := load(content); !errors.Is(err, errors.InvalidConfig) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s returned %v", content, err)
		}
	}
	if _, err := LoadClients("/none/clients.json"); !errors.Is(err, errors.InvalidConfig) {
		t.Errorf("missing file returned %v", err)
	}
}

// TestStatistics checks the numbers of a page and a page without them.
func TestStatistics(t *testing.T) {
	read := func(document string) string {
		var page any
		if err := json.Unmarshal([]byte(document), &page); err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(readStatistics(page))
		return string(data)
	}
	full := `[{"videoPrimaryInfoRenderer":{"superTitleLink":{"runs":[{"text":"1.2K hype points"}]},"dateText":{"simpleText":"Premiered Dec 9, 2026"},
		"viewCount":{"videoViewCountRenderer":{"isLive":true,"originalViewCount":"10717"}},
		"menu":{"segmentedLikeDislikeButtonViewModel":{"likeButtonViewModel":[{"accessibilityText":"like this video along with 1,170 other people"}]}}}},
		{"videoOwnerRenderer":{"subscriberCountText":{"simpleText":"25.6M subscribers"}}},
		{"engagementPanelTitleHeaderRenderer":{"title":{"simpleText":"Comments"},"contextualInfo":{"runs":[{"text":"47"}]}}}]`
	want := `{"like_count":1170,"hype_points":1200,"comment_count":47,"subscriber_count":25600000,"viewer_count":10717,"published_date":"2026-12-09"}`
	if got := read(full); got != want {
		t.Errorf("statistics = %s, want %s", got, want)
	}
	want = `{"like_count":null,"hype_points":null,"comment_count":null,"subscriber_count":null,"viewer_count":null,"published_date":null}`
	if got := read(`{"videoPrimaryInfoRenderer":{"superTitleLink":{"runs":[{"text":"#1 on trending"}]},"dateText":{"simpleText":"Premiered 2 hours ago"}}}`); got != want {
		t.Errorf("statistics without numbers = %s", got)
	}
}

// TestTree checks the readers of the response trees.
func TestTree(t *testing.T) {
	var node any
	if err := json.Unmarshal([]byte(`{"b":[{"item":{"n":1}},{"x":{"item":{"n":2}}}],"runs":[{"text":"a"},{"text":"b"}]}`), &node); err != nil {
		t.Fatal(err)
	}
	if found := collect(node, "item"); len(found) != 2 || dig(found[1], "n") != 2.0 {
		t.Errorf("collect = %v", found)
	}
	if got := text(node); got != "ab" {
		t.Errorf("text = %q", got)
	}
	if dig(node, "b", 9, "x") != nil || dig(nil, "a", 0) != nil {
		t.Error("dig found a missing value")
	}
	for value, want := range map[string]int{"3:08": 188, "1:02:03": 3723, "1,000:00:01": 3600001, "": 0, "LIVE": 0, "49 videos": 0} {
		if got := seconds(value); got != want {
			t.Errorf("seconds(%q) = %d; want %d", value, got, want)
		}
	}
}
