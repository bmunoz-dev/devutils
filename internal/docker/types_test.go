package docker

import "testing"

func TestPortsText(t *testing.T) {
	tests := []struct {
		name  string
		ports []Port
		want  string
	}{
		{"none", nil, ""},
		{"published tcp", []Port{{HostPort: 8080, ContainerPort: 80, Proto: "tcp"}}, "8080→80"},
		{"published udp keeps the protocol", []Port{{HostPort: 53, ContainerPort: 53, Proto: "udp"}}, "53→53/udp"},
		{"exposed only", []Port{{ContainerPort: 5432, Proto: "tcp"}}, "5432/tcp"},
		{"one per IP family is shown once", []Port{
			{HostIP: "0.0.0.0", HostPort: 3000, ContainerPort: 3000, Proto: "tcp"},
			{HostIP: "::", HostPort: 3000, ContainerPort: 3000, Proto: "tcp"},
			{ContainerPort: 9229, Proto: "tcp"},
		}, "3000→3000, 9229/tcp"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PortsText(tt.ports); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
