package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestClientExcludesWorkloadRuntime(t *testing.T) {
	for _, tc := range []struct{ name, command, platform string }{
		{"client", ".", runtime.GOOS},
		{"cloud-amd64", "../cage", "linux"},
		{"cloud-arm64", "../cage", "linux"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"list", "-deps"}
			arch := runtime.GOARCH
			if tc.name != "client" {
				args = append(args, "-tags", "cage_cloud")
				arch = strings.TrimPrefix(tc.name, "cloud-")
			}
			cmd := exec.Command("go", append(args, tc.command)...)
			cmd.Env = append(os.Environ(), "GOOS="+tc.platform, "GOARCH="+arch, "CGO_ENABLED=0")
			checkRuntimeDeps(t, cmd, tc.name == "client")
		})
	}
}

func checkRuntimeDeps(t *testing.T, cmd *exec.Cmd, client bool) {
	t.Helper()
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("list client packages: %v\n%s", err, output)
	}

	forbidden := []string{
		"github.com/Lee-xeo/Claude-Cage/internal/vm",
		"github.com/Lee-xeo/Claude-Cage/internal/limaembed",
		"github.com/lima-vm/lima/v2",
		"github.com/Code-Hex/vz",
		"github.com/lima-vm/go-qcow2reader",
	}
	// Only the server runs containerenv's userspace Ethernet and DNS stack.
	// It passes frames through a pipe and does not launch a hypervisor.
	if client {
		forbidden = append(forbidden, "github.com/containers/gvisor-tap-vsock", "github.com/Lee-xeo/Claude-Cage/internal/containerenv", "github.com/Lee-xeo/Claude-Cage/internal/workbench")
	}
	for _, name := range strings.Fields(string(output)) {
		for _, root := range forbidden {
			if name == root || strings.HasPrefix(name, root+"/") {
				t.Fatalf("executable depends on a VM package: %s", name)
			}
		}
	}
}
