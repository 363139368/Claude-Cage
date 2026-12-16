package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestClientExcludesWorkloadRuntime(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", ".")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("list client packages: %v\n%s", err, output)
	}
	for _, name := range strings.Fields(string(output)) {
		for _, root := range []string{
			"github.com/Lee-xeo/Claude-Cage/internal/vm",
			"github.com/Lee-xeo/Claude-Cage/internal/limaembed",
			"github.com/lima-vm/lima/v2",
			"github.com/Code-Hex/vz",
		} {
			if name == root || strings.HasPrefix(name, root+"/") {
				t.Fatalf("client depends on a VM package: %s", name)
			}
		}
	}
}
