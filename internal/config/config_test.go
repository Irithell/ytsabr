package config

import (
	"flag"
	"io"
	"testing"
	"time"

	"github.com/Irithell/ytsabr/internal/errors"
)

// bind reads the options of a command line.
func bind(arguments ...string) (*Config, error) {
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	c, err := Bind(flags)
	if err != nil {
		return nil, err
	}
	return c, flags.Parse(arguments)
}

// TestBind checks that a flag replaces an environment variable, and that the variable replaces the default.
func TestBind(t *testing.T) {
	t.Setenv("YTSABR_MAX_CONCURRENCY", "7")
	t.Setenv("YTSABR_TIMEOUT_MS", "500")
	t.Setenv("YTSABR_REGION", "BR")
	c, err := bind("--concurrency", "2", "--pretty")
	if err != nil {
		t.Fatal(err)
	}
	if c.Concurrency != 2 || c.Timeout != 500*time.Millisecond || c.Region != "BR" || c.Language != "en" || c.MaxMemory != 64 || !c.Pretty {
		t.Errorf("options = %+v", *c)
	}
	if _, err := bind("--concurrency", "a"); err == nil {
		t.Error("a flag that is not a number was accepted")
	}
	t.Setenv("YTSABR_MAX_CONCURRENCY", "a")
	if _, err := bind(); !errors.Is(err, errors.InvalidConfig) {
		t.Errorf("variable that is not a number = %v", err)
	}
}

// TestValidate checks every limit and the account policy.
func TestValidate(t *testing.T) {
	for _, test := range []struct {
		arguments []string
		valid     bool
	}{
		{nil, true}, {[]string{"--account", "always", "--cookies", "cookies.txt"}, true}, {[]string{"--timeout-ms", "0"}, true},
		{[]string{"--account", "other"}, false}, {[]string{"--account", "always"}, false}, {[]string{"--concurrency", "0"}, false},
		{[]string{"--max-memory-mb", "0"}, false}, {[]string{"--timeout-ms", "-1"}, false}, {[]string{"--region", ""}, false},
	} {
		c, err := bind(test.arguments...)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Validate(); (err == nil) != test.valid || err != nil && !errors.Is(err, errors.InvalidConfig) {
			t.Errorf("%v = %v", test.arguments, err)
		}
	}
}
