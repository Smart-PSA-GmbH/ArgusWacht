// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package control

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/policy"
	"golang.org/x/crypto/ssh"
)

func openServers(t *testing.T, path string, demo bool) *Control {
	t.Helper()
	c, err := Open(path, hosts, "", demo)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func serverCA(t *testing.T) []byte {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "site")
	if err := identity.Provision(dir, "127.0.0.1", []string{"web", "win"}); err != nil {
		t.Fatal(err)
	}
	ca, err := os.ReadFile(filepath.Join(dir, "server", "ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	return ca
}

func sshServer() Registration {
	return Registration{
		Host:   policy.Host{Name: "linux-1", Platform: "linux", Allow: []policy.Grant{}},
		Method: "ssh", Address: "10.1.2.3", Port: 22, Account: "svc_monitor",
		Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(make([]byte, 32)),
	}
}

func windowsCollector() Registration {
	return Registration{
		Host: policy.Host{
			Name: "windows-1", Platform: "windows", Allow: []policy.Grant{},
			Collectors: []string{"native", "ipban", "json"}, Applications: []string{"portal"},
		},
		Method: "collector",
	}
}

func configure(t *testing.T, c *Control, operation string, r Registration, ca []byte) []byte {
	t.Helper()
	revision := c.View().Revision
	changed := c.Changes()
	bundle, err := c.Configure(ServerChange{Revision: revision, Operation: operation, Server: r}, ca)
	if err != nil {
		t.Fatalf("%s %s: %v", operation, r.Name, err)
	}
	if c.View().Revision != revision+1 || (len(bundle) != 0) != (operation == "enroll") {
		t.Fatalf("unexpected revision or download for %s", operation)
	}
	select {
	case <-changed:
	default:
		t.Fatal("commit did not notify subscribers")
	}
	return bundle
}

func rejectChange(t *testing.T, c *Control, operation string, r Registration, ca []byte) {
	t.Helper()
	before, servers, changed := c.View(), c.Servers(), c.Changes()
	bundle, err := c.Configure(ServerChange{Revision: before.Revision, Operation: operation, Server: r}, ca)
	if err == nil || bundle != nil || !reflect.DeepEqual(before, c.View()) || !reflect.DeepEqual(servers, c.Servers()) || changed != c.Changes() {
		t.Fatalf("%s unexpectedly accepted or changed state for %s", operation, r.Name)
	}
}

func disabledServers(t *testing.T, c *Control, keys ...string) {
	t.Helper()
	if err := c.Update(Patch{Revision: c.View().Revision, Disabled: &keys}); err != nil {
		t.Fatal(err)
	}
}

func serverView(t *testing.T, c *Control, name string) ServerView {
	t.Helper()
	for _, s := range c.Servers() {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("missing server %s", name)
	return ServerView{}
}

func TestManagedSSH(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	r := sshServer()
	before := c.Hosts()
	stale := ServerChange{Revision: c.View().Revision, Operation: "remove", Server: r}
	configure(t, c, "create", r, nil)
	if _, ok := before[r.Name]; ok || c.Enabled(r.Name, "ssh") || len(c.Targets()) != 0 {
		t.Fatal("creation changed a previous snapshot or activated a target")
	}
	if bundle, err := c.Configure(stale, nil); !errors.Is(err, ErrConflict) || bundle != nil {
		t.Fatal("stale revision accepted")
	}
	rejectChange(t, c, "create", r, nil)
	rejectChange(t, c, "enroll", r, serverCA(t))
	view := serverView(t, c, r.Name)
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(view.PublicKey))
	if err != nil || key.Type() != ssh.KeyAlgoED25519 || !view.Managed || view.Enrolled {
		t.Fatal("missing Ed25519 public key for managed SSH server")
	}
	public, err := json.Marshal([]any{c.View(), c.Servers(), c.Hosts()})
	seed := base64.StdEncoding.EncodeToString(c.current.Servers[r.Name].Seed)
	if err != nil || seed == "" || bytes.Contains(public, []byte(seed)) || bytes.Contains(public, []byte("ssh_seed")) {
		t.Fatal("SSH seed missing or exposed in public views")
	}
	disabledServers(t, c, r.Name+"/ssh")
	if len(c.Targets()) != 0 {
		t.Fatal("Linux target active with its only service disabled")
	}
	disabledServers(t, c)
	c = openServers(t, path, false)
	target, ok := c.Targets()[r.Name]
	if !ok || !bytes.Equal(target.Signer.PublicKey().Marshal(), key.Marshal()) || target.Account != r.Account ||
		target.Address != r.Address || target.Port != r.Port || target.Fingerprint != r.Fingerprint || !c.Enabled(r.Name, "ssh") {
		t.Fatal("lost target identity or activation on restart")
	}
	if _, ok := c.Collector(r.Name, []byte("certificate")); ok {
		t.Fatal("direct SSH target accepted a collector")
	}
	configure(t, c, "update", r, nil)
	if len(c.Targets()) != 0 || serverView(t, c, r.Name).PublicKey != view.PublicKey {
		t.Fatal("update failed to disable monitoring or changed an unchanged identity")
	}
	r.Account = "new_reader"
	configure(t, c, "update", r, nil)
	rotated := serverView(t, c, r.Name).PublicKey
	if rotated == "" || rotated == view.PublicKey {
		t.Fatal("new account reused the previous key")
	}
	r.Fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	configure(t, c, "update", r, nil)
	if serverView(t, c, r.Name).PublicKey == rotated {
		t.Fatal("new host identity reused the previous key")
	}
	wrong := r
	wrong.Platform, wrong.Account = "windows", `wache\svc_monitor`
	rejectChange(t, c, "update", wrong, nil)
	disabledServers(t, c, r.Name, r.Name+"/ssh", "web/portal")
	configure(t, c, "remove", r, nil)
	c = openServers(t, path, false)
	if _, ok := c.Host(r.Name); ok || len(c.Targets()) != 0 || !slices.Equal(c.View().Disabled, []string{"web/portal"}) {
		t.Fatal("removal left state behind or changed unrelated switches")
	}
}

func TestCollectorEnrollmentAndModeChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	ca, r := serverCA(t), windowsCollector()
	configure(t, c, "create", r, nil)
	if _, ok := c.Collector(r.Name, nil); ok || len(c.Certificates()) != 0 || c.Enabled(r.Name, "") {
		t.Fatal("collector was trusted or enabled before enrollment")
	}
	rejectChange(t, c, "enroll", r, []byte("invalid CA"))
	configure(t, c, "enroll", r, ca)
	if len(c.Certificates()) != 1 || !serverView(t, c, r.Name).Enrolled {
		t.Fatal("missing enrollment")
	}
	first := c.Certificates()[0]
	if _, ok := c.Collector(r.Name, []byte("wrong certificate")); ok {
		t.Fatal("accepted a different certificate")
	}
	disabledServers(t, c, "win", r.Name+"/ipban", r.Name+"/portal", r.Name+"/network")
	c = openServers(t, path, false)
	if _, ok := c.Collector(r.Name, first); !ok || !c.Enabled(r.Name, "rdp") || c.Enabled(r.Name, "ipban") {
		t.Fatal("certificate or service switches lost on restart")
	}
	configure(t, c, "enroll", r, ca)
	second := c.Certificates()[0]
	if _, ok := c.Collector(r.Name, first); ok || c.Enabled(r.Name, "") {
		t.Fatal("rotation left the old credential or monitoring active")
	}
	r.Collectors, r.Applications = []string{"native"}, nil
	configure(t, c, "update", r, nil)
	if _, ok := c.Collector(r.Name, second); !ok || !slices.Equal(c.View().Disabled, []string{"win", r.Name, r.Name + "/network"}) {
		t.Fatal("service update changed identity or retained removed service keys")
	}
	sshReg := sshServer()
	sshReg.Host, sshReg.Account, sshReg.Address = r.Host, `wache\svc_monitor`, "dc.wache.local"
	configure(t, c, "update", sshReg, nil)
	if _, ok := c.Collector(r.Name, second); ok || len(c.Certificates()) != 0 || serverView(t, c, r.Name).PublicKey == "" {
		t.Fatal("switch to SSH retained client trust or failed to issue a public key")
	}
	disabledServers(t, c, r.Name+"/network", r.Name+"/rdp", r.Name+"/interactive")
	if len(c.Targets()) != 0 {
		t.Fatal("Windows target active while all services are disabled")
	}
	disabledServers(t, c, r.Name+"/network", r.Name+"/rdp")
	if target, ok := c.Targets()[r.Name]; !ok || target.Account != sshReg.Account {
		t.Fatal("Windows target missing with one enabled service")
	}
	configure(t, c, "update", r, nil)
	if _, ok := c.Collector(r.Name, second); ok || len(c.Targets()) != 0 || serverView(t, c, r.Name).PublicKey != "" {
		t.Fatal("switch back to collector restored stale access")
	}
	configure(t, c, "enroll", r, ca)
	configure(t, c, "remove", r, nil)
	if len(c.Certificates()) != 0 || len(c.View().Disabled) != 0 {
		t.Fatal("collector removal left credentials or switches behind")
	}
}

func TestPairCollectorRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	r := windowsCollector()
	configure(t, c, "create", r, nil)
	configure(t, c, "enroll", r, serverCA(t))
	previous := c.Certificates()[0]
	disabledServers(t, c, "win", r.Name+"/ipban")
	if !c.Enabled(r.Name, "") {
		t.Fatal("collector was not activated before rotation")
	}
	cert, err := identity.NewCollector(r.Name)
	if err != nil {
		t.Fatal(err)
	}
	revision, changed := c.View().Revision, c.Changes()
	c.path = filepath.Dir(path)
	if err := c.PairCollector(revision, r.Name, cert.Leaf.Raw); err == nil {
		t.Fatal("failed save reported as a successful pairing")
	}
	c.path = path
	if _, ok := c.Collector(r.Name, previous); !ok || !c.Enabled(r.Name, "") || changed != c.Changes() {
		t.Fatal("failed pairing invalidated the active collector")
	}
	der := bytes.Clone(cert.Leaf.Raw)
	if err := c.PairCollector(revision, r.Name, der); err != nil {
		t.Fatal(err)
	}
	clear(der)
	if _, ok := c.Collector(r.Name, cert.Leaf.Raw); !ok || changed == c.Changes() || c.View().Revision != revision+1 {
		t.Fatal("new collector not pinned or observers not notified")
	}
	if err := c.PairCollector(revision, r.Name, previous); !errors.Is(err, ErrConflict) {
		t.Fatalf("replayed approval returned %v", err)
	}
	c = openServers(t, path, false)
	if _, ok := c.Collector(r.Name, previous); ok || c.Enabled(r.Name, "") {
		t.Fatal("rotation left monitoring or previous credentials active")
	}
	if _, ok := c.Collector(r.Name, cert.Leaf.Raw); !ok || !slices.Equal(c.View().Disabled, []string{"win", r.Name, r.Name + "/ipban"}) {
		t.Fatal("pin or source switches lost on restart")
	}
}

func TestPairCollectorRejectsInvalidApprovals(t *testing.T) {
	c := openServers(t, "", false)
	r, direct := windowsCollector(), sshServer()
	configure(t, c, "create", r, nil)
	configure(t, c, "create", direct, nil)
	demo := openServers(t, "", true)
	configure(t, demo, "create", r, nil)
	issue := func(name string) []byte {
		t.Helper()
		cert, err := identity.NewCollector(name)
		if err != nil {
			t.Fatal(err)
		}
		return cert.Leaf.Raw
	}
	rejectChange(t, c, "pair", r, issue(r.Name))
	raw := []byte(`{"operation":"pair","server":{"name":"windows-1"},"client_der":"AA=="}`)
	if policy.DecodeJSON(raw, &ServerChange{}) == nil {
		t.Fatal("client certificate must not be a field of a settings request")
	}
	for _, invalid := range []struct {
		cfg  *Control
		name string
		der  []byte
	}{
		{c, r.Name, nil},
		{c, r.Name, issue("other")},
		{c, direct.Name, issue(direct.Name)},
		{c, "unknown", issue("unknown")},
		{c, "web", issue("web")},
		{demo, r.Name, issue(r.Name)},
	} {
		changed := invalid.cfg.Changes()
		err := invalid.cfg.PairCollector(invalid.cfg.View().Revision, invalid.name, invalid.der)
		if err == nil || changed != invalid.cfg.Changes() || len(invalid.cfg.Certificates()) != 0 {
			t.Fatalf("invalid pairing accepted for %q", invalid.name)
		}
	}
}

func TestServerValidationAndLegacy(t *testing.T) {
	c := openServers(t, "", false)
	r := sshServer()
	for _, op := range []string{"remove", "update", "enroll", "unknown"} {
		rejectChange(t, c, op, r, nil)
	}
	for _, mutate := range []func(*Registration){
		func(r *Registration) { r.Name = "../outside" },
		func(r *Registration) { r.Platform = "invalid" },
		func(r *Registration) { r.Method = "password" },
		func(r *Registration) { r.Method = "collector" },
		func(r *Registration) { r.Allow = nil },
		func(r *Registration) { r.Allow = []policy.Grant{{Service: "ssh", User: "admin"}} },
		func(r *Registration) { r.Collectors = []string{"native", "fail2ban"} },
		func(r *Registration) { r.Address = "localhost" },
		func(r *Registration) { r.Address = "::1" },
		func(r *Registration) { r.Address = "198.51.100.12" },
		func(r *Registration) { r.Address = "https://internal" },
		func(r *Registration) { r.Port = 0 },
		func(r *Registration) { r.Port = 65536 },
		func(r *Registration) { r.Account = "root" },
		func(r *Registration) { r.Platform = "windows" },
		func(r *Registration) { r.Fingerprint = "" },
		func(r *Registration) { r.Fingerprint = "SHA256:short" },
	} {
		bad := r
		mutate(&bad)
		rejectChange(t, c, "create", bad, nil)
	}
	r.Name = "web"
	for _, op := range []string{"create", "update", "remove", "enroll"} {
		rejectChange(t, c, op, r, nil)
	}
	legacy := serverView(t, c, "web")
	if _, ok := c.Collector("web", nil); !ok || legacy.Managed || legacy.Method != "collector" || !slices.Contains(legacy.Services, "portal") {
		t.Fatal("legacy host was changed")
	}
}

func TestDemoNeverConnectsOrEnrolls(t *testing.T) {
	c := openServers(t, "", true)
	r := sshServer()
	r.Fingerprint = ""
	configure(t, c, "create", r, nil)
	collector := windowsCollector()
	configure(t, c, "create", collector, nil)
	disabledServers(t, c)
	rejectChange(t, c, "enroll", collector, serverCA(t))
	if len(c.Targets()) != 0 || len(c.Certificates()) != 0 || serverView(t, c, r.Name).PublicKey != "" {
		t.Fatal("demo exposed live access")
	}
}

func TestFailedEnrollmentSaveKeepsPreviousPin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	c := openServers(t, path, false)
	r, ca := windowsCollector(), serverCA(t)
	configure(t, c, "create", r, nil)
	configure(t, c, "enroll", r, ca)
	previous := c.Certificates()[0]
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "PRIVATE KEY") || strings.Contains(string(data), "ssh_seed") {
		t.Fatal("expected public collector data only")
	}
	c.path = filepath.Dir(path)
	rejectChange(t, c, "enroll", r, ca)
	if _, ok := c.Collector(r.Name, previous); !ok {
		t.Fatal("failed save invalidated active credential")
	}
}

func TestRejectInvalidStoredCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	collector, direct := windowsCollector(), sshServer()
	_, wrongAlias, err := identity.Enroll(serverCA(t), "different")
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []managed{
		{Registration: direct, Seed: []byte("short")},
		{Registration: direct, Seed: make([]byte, 32), Certificate: wrongAlias},
		{Registration: collector, Seed: make([]byte, 32)},
		{Registration: collector, Certificate: []byte("not a certificate")},
		{Registration: collector, Certificate: wrongAlias},
	} {
		state := settings{Revision: 1, Cooldown: 300, Servers: map[string]managed{invalid.Name: invalid}}
		if err := save(path, state); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, hosts, "", false); err == nil {
			t.Fatalf("invalid stored credentials accepted for %s", invalid.Name)
		}
	}
}
