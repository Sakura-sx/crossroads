package api

import (
	"os/exec"
	"strings"
	"testing"
)

// Every route is a tool or says why not, and every tool is well formed.
func TestMCPCatalogCoversRoutes(t *testing.T) {
	tools, errs := routeTools()
	for _, err := range errs {
		t.Error(err)
	}
	if len(tools) < 100 {
		t.Errorf("only %d route tools", len(tools))
	}
	for _, tool := range tools {
		if len(tool.tool) > 64 || strings.ToLower(tool.tool) != tool.tool {
			t.Errorf("tool name %q", tool.tool)
		}
		// Anything that changes something other people see, or that's money,
		// asks first: every staff write does.
		if strings.HasPrefix(tool.scope, "admin:") && tool.route.Method != "GET" && !tool.confirm {
			t.Errorf("%s changes things as an admin without asking", tool.tool)
		}
		if strings.Contains(tool.route.Pattern, "/hcb/") && tool.route.Method != "GET" && tool.scope != "admin:payouts" {
			t.Errorf("%s moves money without admin:payouts", tool.tool)
		}
	}
}

// mcp_routes_gen.go is what mcpgen makes of the code as it is now.
func TestMCPRoutesUpToDate(t *testing.T) {
	if testing.Short() {
		t.Skip("type-checks the whole package")
	}
	out, err := exec.Command("go", "run", "./mcpgen", "-check").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
