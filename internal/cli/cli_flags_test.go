package cli

import "testing"

func TestFlagIsAndValue(t *testing.T) {
	if !flagIs("--from", "--from") || !flagIs("--from=a", "--from") || flagIs("--from-server", "--from") || flagIs("from", "--from") {
		t.Fatal("flagIs")
	}
	args := []string{"--from=a=b", "--to", "c", "--last"}
	i := 0
	if value, err := flagValue(args, &i); err != nil || value != "a=b" || i != 0 {
		t.Fatal(value, err, i)
	}
	i = 1
	if value, err := flagValue(args, &i); err != nil || value != "c" || i != 2 {
		t.Fatal(value, err, i)
	}
	i = 3
	if _, err := flagValue(args, &i); err == nil || err.Error() != "--last needs a value" || i != 3 {
		t.Fatal(err, i)
	}
}
