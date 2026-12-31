// Package config loads and validates the options shared by every command.
package config

import (
	stderrors "errors"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/Irithell/ytsabr/internal/errors"
)

// Account policies.
const (
	AccountAuto   = "auto"
	AccountAlways = "always"
	AccountNever  = "never"
)

// Config holds the common options.
type Config struct {
	Cookies     string
	Account     string
	CacheDir    string
	Clients     string
	FFmpeg      string
	Language    string
	Region      string
	Concurrency int
	// MaxMemory is the greatest size in MiB of a download kept in memory.
	MaxMemory       int
	Timeout         time.Duration
	ShutdownTimeout time.Duration
	Pretty          bool
}

// Bind registers the common flags. Environment variables provide the defaults.
func Bind(flags *flag.FlagSet) (*Config, error) {
	c := &Config{}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = os.TempDir()
	}
	flags.StringVar(&c.Cookies, "cookies", os.Getenv("YTSABR_COOKIES_PATH"), "`path` Netscape cookies.txt file of a YouTube account")
	flags.StringVar(&c.Account, "account", env("YTSABR_ACCOUNT", AccountAuto), "`policy` Use of the account: auto, always or never")
	flags.StringVar(&c.CacheDir, "cache-dir", env("YTSABR_CACHE_DIR", filepath.Join(cache, "ytsabr")), "`path` Directory of the saved sessions and player scripts (default: ytsabr in the user cache directory)")
	flags.StringVar(&c.Clients, "clients-file", os.Getenv("YTSABR_CLIENTS_PATH"), "`path` JSON file with changes of the YouTube clients")
	flags.StringVar(&c.FFmpeg, "ffmpeg", env("YTSABR_FFMPEG_PATH", "ffmpeg"), "`path` Path of the ffmpeg binary (default: ffmpeg)")
	// The help shows no path of the current user.
	for _, name := range []string{"cookies", "cache-dir", "clients-file", "ffmpeg"} {
		flags.Lookup(name).DefValue = ""
	}
	flags.StringVar(&c.Language, "language", env("YTSABR_LANGUAGE", "en"), "`code` Language of titles and YouTube messages")
	flags.StringVar(&c.Region, "region", env("YTSABR_REGION", "US"), "`code` Country of search results")
	flags.BoolVar(&c.Pretty, "pretty", false, "Indent the JSON output")
	numbers := []struct {
		name, variable, usage string
		fallback              int
		set                   func(int)
	}{
		{"concurrency", "YTSABR_MAX_CONCURRENCY", "`n` Simultaneous downloads", 4, func(n int) { c.Concurrency = n }},
		{"max-memory-mb", "YTSABR_MAX_MEMORY_MB", "`MiB` Greatest size of a download kept in memory", 64, func(n int) { c.MaxMemory = n }},
		{"timeout-ms", "YTSABR_TIMEOUT_MS", "`ms` Time limit of one download, 0 for none", 1800000, func(n int) { c.Timeout = time.Duration(n) * time.Millisecond }},
		{"shutdown-timeout-ms", "YTSABR_SHUTDOWN_TIMEOUT_MS", "`ms` Time for running worker requests after a stop signal", 10000, func(n int) { c.ShutdownTimeout = time.Duration(n) * time.Millisecond }},
	}
	for _, number := range numbers {
		value := number.fallback
		if raw := os.Getenv(number.variable); raw != "" {
			if value, err = strconv.Atoi(raw); err != nil {
				return nil, errors.New(errors.InvalidConfig, "%s is not a number", number.variable)
			}
		}
		number.set(value)
		flags.Func(number.name, number.usage+" (default: "+strconv.Itoa(value)+")", func(raw string) error {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				return stderrors.New("not a number")
			}
			number.set(parsed)
			return nil
		})
	}
	return c, nil
}

// env returns an environment variable or a default value.
func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

// Validate checks the limits and the account policy.
func (c *Config) Validate() error {
	switch {
	case c.Account != AccountAuto && c.Account != AccountAlways && c.Account != AccountNever:
		return errors.New(errors.InvalidConfig, "account policy %q is unknown", c.Account)
	case c.Account == AccountAlways && c.Cookies == "":
		return errors.New(errors.InvalidConfig, "account policy always needs a cookies file")
	case c.Concurrency < 1:
		return errors.New(errors.InvalidConfig, "concurrency is not positive")
	case c.MaxMemory < 1:
		return errors.New(errors.InvalidConfig, "memory limit is not positive")
	case c.Timeout < 0 || c.ShutdownTimeout < 0:
		return errors.New(errors.InvalidConfig, "time limit is negative")
	case c.CacheDir == "" || c.FFmpeg == "" || c.Language == "" || c.Region == "":
		return errors.New(errors.InvalidConfig, "cache directory, ffmpeg, language or region is empty")
	}
	return nil
}
