package output

import (
	"bytes"
	"testing"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestPrinter_ColorDetection(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"buffer is not a TTY", nil, false},
		{"FORCE_COLOR forces", map[string]string{"FORCE_COLOR": "1"}, true},
		{"NO_COLOR beats FORCE_COLOR", map[string]string{"NO_COLOR": "1", "FORCE_COLOR": "1"}, false},
		{"TERM=dumb disables", map[string]string{"TERM": "dumb", "FORCE_COLOR": "1"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewWithEnv(&bytes.Buffer{}, &bytes.Buffer{}, false, envFrom(tt.env))
			if got := p.ColorEnabled(); got != tt.want {
				t.Errorf("ColorEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPrinter_InfoGoesToStderr(t *testing.T) {
	var out, errBuf bytes.Buffer
	p := New(&out, &errBuf, false)
	p.Infof("hola")
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
	if errBuf.String() != "hola" {
		t.Errorf("stderr = %q, want %q", errBuf.String(), "hola")
	}
}

func TestPrinter_JSON(t *testing.T) {
	var out bytes.Buffer
	p := New(&out, &bytes.Buffer{}, true)
	if err := p.JSON(map[string]int{"a": 1}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "{\"a\":1}\n"; got != want {
		t.Errorf("JSON output = %q, want %q", got, want)
	}
}

func TestPrinter_Table(t *testing.T) {
	var out bytes.Buffer
	p := New(&out, &bytes.Buffer{}, false)
	p.Table([]string{"NOMBRE", "ESTADO"}, [][]string{{"web", "up"}, {"db", "exited"}})
	want := "NOMBRE  ESTADO\nweb     up\ndb      exited\n"
	if out.String() != want {
		t.Errorf("table = %q, want %q", out.String(), want)
	}
}
