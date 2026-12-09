package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCRDsInstallBeforeTheManager(t *testing.T) {
	root := filepath.Join("..", "..", "config")
	install, err := os.ReadFile(filepath.Join(root, "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(install)
	crd := strings.Index(text, "crd/bases")
	mgr := strings.Index(text, "manager/manager.yaml")
	if crd < 0 || mgr < 0 || crd > mgr {
		t.Fatalf("install order crd=%d manager=%d", crd, mgr)
	}
	kust, err := os.ReadFile(filepath.Join(root, "kustomization.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	crd = strings.Index(string(kust), "- crd")
	mgr = strings.Index(string(kust), "manager/manager.yaml")
	if crd < 0 || mgr < 0 || crd > mgr {
		t.Fatalf("kustomize order crd=%d manager=%d", crd, mgr)
	}
	wave, err := os.ReadFile(filepath.Join(root, "crd", "kustomization.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(wave), `argocd.argoproj.io/sync-wave: "-1"`) {
		t.Fatalf("crd sync wave missing:\n%s", wave)
	}
	app, err := os.ReadFile(filepath.Join(root, "argocd", "application.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(app), "path: operator/config") {
		t.Fatalf("application does not point at operator/config:\n%s", app)
	}
}

func TestRoleIsNamespacedAndLeastPrivilege(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config", "rbac", "role.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, "kind: Role") {
		t.Fatal("operator RBAC is not a namespace Role")
	}
	if strings.Contains(text, "kind: ClusterRole") {
		t.Fatal("operator RBAC includes a ClusterRole")
	}
	for _, forbidden := range []string{"secrets", "nodes", "clusterroles", "pods/exec"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("role grants %s", forbidden)
		}
	}
	for _, need := range []string{"agentfleets", "agentendpoints", "deployments", "events"} {
		if !strings.Contains(text, need) {
			t.Fatalf("role missing %s", need)
		}
	}
}
