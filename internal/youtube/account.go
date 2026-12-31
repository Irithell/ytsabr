package youtube

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Irithell/ytsabr/internal/errors"
)

// origin is the address that signs account requests.
const origin = "https://www.youtube.com"

// Account signs requests with the cookies of a signed-in browser. The cookies stay in memory.
type Account struct {
	cookies string
	secrets [3]string
}

// signatures lists the authorization schemes and the cookies that sign them.
var signatures = [3]struct{ scheme, cookie string }{
	{"SAPISIDHASH", "SAPISID"}, {"SAPISID1PHASH", "__Secure-1PAPISID"}, {"SAPISID3PHASH", "__Secure-3PAPISID"},
}

// LoadAccount reads the YouTube cookies of a Netscape cookies.txt file. The file is never changed.
func LoadAccount(path string) (*Account, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New(errors.CookiesInvalid, "cookies file: %v", err)
	}
	defer file.Close()
	account := &Account{}
	var pairs []string
	lines := bufio.NewScanner(file)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		field := strings.Split(strings.TrimPrefix(strings.TrimRight(lines.Text(), "\r"), "#HttpOnly_"), "\t")
		if len(field) != 7 {
			continue
		}
		domain, expires, name, value := strings.TrimPrefix(field[0], "."), field[4], field[5], field[6]
		if domain != "youtube.com" && !strings.HasSuffix(domain, ".youtube.com") {
			continue
		}
		if limit, err := strconv.ParseInt(expires, 10, 64); err == nil && limit > 0 && limit < time.Now().Unix() {
			continue
		}
		pairs = append(pairs, name+"="+value)
		for index, signature := range signatures {
			if name == signature.cookie {
				account.secrets[index] = value
			}
		}
	}
	if err := lines.Err(); err != nil {
		return nil, errors.New(errors.CookiesInvalid, "cookies file: %v", err)
	}
	if account.secrets == [3]string{} {
		return nil, errors.New(errors.CookiesInvalid, "cookies file has no valid YouTube session")
	}
	account.cookies = strings.Join(pairs, "; ")
	return account, nil
}

// sign adds the cookies and the authorization of the account to a request for www.youtube.com.
func (a *Account) sign(request *http.Request, now time.Time) {
	var values []string
	for index, secret := range a.secrets {
		if secret != "" {
			sum := sha1.Sum(fmt.Appendf(nil, "%d %s %s", now.Unix(), secret, origin))
			values = append(values, fmt.Sprintf("%s %d_%s", signatures[index].scheme, now.Unix(), hex.EncodeToString(sum[:])))
		}
	}
	request.Header.Set("Cookie", a.cookies)
	request.Header.Set("Authorization", strings.Join(values, " "))
	request.Header.Set("X-Goog-AuthUser", "0")
	request.Header.Set("X-Origin", origin)
}
