package youtube

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ytsabr/internal/errors"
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
	api := New("en", "US", t.TempDir(), &Account{cookies: "secret"})
	for _, address := range []string{"https://example.com/", "http://www.youtube.com/", "https://www.youtube.com.example.com/"} {
		if _, err := api.get(t.Context(), address, "", Access{Account: true}); !errors.Is(err, errors.ResponseInvalid) {
			t.Errorf("get(%q) error = %v", address, err)
		}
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
	for value, want := range map[string]int{"3:08": 188, "1:02:03": 3723, "": 0, "LIVE": 0, "49 videos": 0} {
		if got := seconds(value); got != want {
			t.Errorf("seconds(%q) = %d; want %d", value, got, want)
		}
	}
}
