package docker

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// An engine that cannot be reached (here: a socket that does not exist, the
// same failure as Docker Desktop being off) gives a Spanish error that
// matches ErrEngineDown and hides the SDK's English dial message.
func TestEngineErr_ConnectionFailedIsEngineDown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a unix socket path")
	}
	sock := filepath.Join(t.TempDir(), "absent.sock")
	e, err := NewEngine(Endpoint{Host: "unix://" + sock})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	_, err = e.ListContainers(context.Background(), true)
	if !errors.Is(err, ErrEngineDown) {
		t.Fatalf("want ErrEngineDown, got %v", err)
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "no se pudieron listar los contenedores: ") || !strings.Contains(msg, "Docker no responde") {
		t.Errorf("unexpected message %q", msg)
	}
	if strings.Contains(msg, "daemon") || strings.Contains(msg, sock) {
		t.Errorf("the raw SDK error leaked into %q", msg)
	}
}

// Other errors keep their cause, wrapped with the Spanish context.
func TestEngineErr_OtherErrorsKeepCause(t *testing.T) {
	cause := errors.New("boom")
	err := engineErr(cause, "no se pudo detener «%s»", "api")
	if !errors.Is(err, cause) || errors.Is(err, ErrEngineDown) {
		t.Fatalf("got %v", err)
	}
	if err.Error() != "no se pudo detener «api»: boom" {
		t.Errorf("got %q", err.Error())
	}
	if engineErr(nil, "x") != nil {
		t.Error("nil stays nil")
	}
}

// A socket the user may not open (the usual case on a native engine before
// the user joins the docker group) is not "Docker is off": it gives
// ErrEnginePermission, which says how to fix it, and not ErrEngineDown.
func TestEngineErr_PermissionDenied(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a unix socket and a non-root user")
	}
	sock := filepath.Join(t.TempDir(), "docker.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := os.Chmod(sock, 0); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(Endpoint{Host: "unix://" + sock})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	err = e.Ping(context.Background())
	if !errors.Is(err, ErrEnginePermission) || errors.Is(err, ErrEngineDown) {
		t.Fatalf("want ErrEnginePermission only, got %v", err)
	}
	if want := "no se pudo conectar con Docker: sin permiso para usar el socket de Docker: "; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("message %q should start with %q", err.Error(), want)
	}
	if !strings.Contains(err.Error(), "grupo docker") || strings.Contains(err.Error(), "daemon") {
		t.Errorf("unexpected message %q", err.Error())
	}
}
