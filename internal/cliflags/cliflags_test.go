package cliflags

import (
	"flag"
	"io"
	"testing"
)

func parse(t *testing.T, args ...string) (*Flags, error) {
	t.Helper()

	fs := flag.NewFlagSet("volcago", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	flags := Register(fs)

	return flags, fs.Parse(args)
}

func TestUniqueCollectionFlag(t *testing.T) {
	flags, err := parse(t)
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if got := flags.GenerateOption().UniqueCollectionName; got != "" {
		t.Errorf("UniqueCollectionName without the flag = %q, want empty", got)
	}

	flags, err = parse(t, "-unique-collection", "Records")
	if err != nil {
		t.Fatalf("%+v", err)
	}
	if got := flags.GenerateOption().UniqueCollectionName; got != "Records" {
		t.Errorf("UniqueCollectionName = %q, want Records", got)
	}

	if _, err := parse(t, "-unique-collection", ""); err == nil {
		t.Error("an empty -unique-collection is accepted")
	}
}
