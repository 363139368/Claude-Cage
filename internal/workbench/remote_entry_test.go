package workbench

import (
	"encoding/json"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/Lee-xeo/Claude-Cage/internal/remotehost"
)

func TestSSHAcceptsRunningMacManifest(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the workbench reports the actual Mac host platform")
	}
	s := testServer(t)
	s.instanceID = randomToken()
	w := httptest.NewRecorder()
	s.remoteManifest(w, httptest.NewRequest("GET", "/api/remote/manifest", nil))
	var m remotehost.ServerManifest
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	// ServerEntry adds the one-time launch ticket after reading the manifest.
	m.Ticket = randomToken()
	if err := remotehost.ValidateManifest(m); err != nil {
		t.Fatal(err)
	}
	if m.Platform != "darwin" || m.Capabilities["client_project_share"] {
		t.Fatal("expected Mac without container-only project sharing")
	}
}
