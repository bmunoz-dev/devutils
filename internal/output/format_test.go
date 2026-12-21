package output

import "testing"

func TestFormat(t *testing.T) {
	if got := Bytes(327155712); got != "312MiB" {
		t.Errorf("Bytes = %q", got)
	}
	if got := Percent(12.345); got != "12.3%" {
		t.Errorf("Percent = %q", got)
	}
	if got := Rate(1258291); got != "1.2MiB/s" {
		t.Errorf("Rate = %q", got)
	}
	if NA != "n/d" {
		t.Errorf("NA = %q", NA)
	}
}
