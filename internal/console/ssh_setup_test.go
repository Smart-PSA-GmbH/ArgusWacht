// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package console

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"feuerwache.local/monitor/internal/control"
)

func TestSSHSetupTemplates(t *testing.T) {
	const url = "http://127.0.0.1:8789/ssh-setup.json"
	demo, _ := dashboard(t, true, "", "")
	if request(demo, httptest.NewRequest("GET", url, nil)).Code != 404 {
		t.Fatal("demo exposed account provisioning")
	}
	cfg, err := control.Open("", nil, "", false)
	if err != nil {
		t.Fatal(err)
	}
	rotation, err := os.ReadFile("../../examples/arguswacht-docker-logrotate")
	if err != nil {
		t.Fatal(err)
	}
	h := HandlerWithLearning(nil, cfg, new(Logs), "", adminPassword, slog.Default(), Learning{DockerRotation: rotation}, "")
	r := httptest.NewRequest("GET", url, nil)
	r.SetBasicAuth("admin", adminPassword)
	w := request(h, r)
	var templates map[string]string
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &templates) != nil || strings.Contains(w.Body.String(), adminPassword) {
		t.Fatal("invalid setup templates")
	}
	if !strings.Contains(templates["docker"], strings.TrimSpace(string(dockerUnit))) ||
		!strings.Contains(templates["docker"], "create 0640 root @ACCOUNT@") ||
		!strings.Contains(templates["checks"], "LoadState") {
		t.Fatal("missing export guard or installation templates")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("browser script test requires Node")
	}
	js, err := assets.ReadFile("app.js")
	if err != nil {
		t.Fatal(err)
	}
	start, end := bytes.Index(js, []byte("function sshSetupScript(")), bytes.Index(js, []byte("function linuxSetupPanel("))
	if start < 0 || end <= start {
		t.Fatal("missing script generator")
	}
	script := string(js[start:end]) + `
const assert = require('node:assert/strict');
const templates = JSON.parse(require('node:fs').readFileSync(0,'utf8'));
const input = {account:'svc_reader', passwordMode:true, password:'must-never-copy', key:'', fingerprint:''};
for (const account of ['root','-bad','x'.repeat(33),"user';echo hello",'user\nsecond']) {
  assert.throws(() => sshSetupScript(templates,{...input,account},[]));
}
for (const field of ['key','fingerprint']) {
  assert.throws(() => sshSetupScript(templates,{...input,[field]:"bad'\n"},[]));
}
const basic = sshSetupScript(templates,input,[]);
assert.match(basic,/passwd "\$account" <\/dev\/tty/);
assert.doesNotMatch(basic,/must-never-copy|docker\.jsonl|setfacl|sudoers/);
const full = sshSetupScript(templates,{...input,passwordMode:false,key:'ssh-ed25519 '+'A'.repeat(68),
  fingerprint:'SHA256:'+'B'.repeat(43)},['docker','nginx','apache','mqtt']);
assert.doesNotMatch(full,/must-never-copy|@[A-Z]+@|sudoers/);
for(const expected of ['create 0640 root svc_reader','/var/log/nginx/access.log','/var/log/apache2/error.log',
  '/var/log/mosquitto/mosquitto.log','restrict %s','login=\'key\'']) assert.ok(full.includes(expected));
process.stdout.write(JSON.stringify([basic,full]));`
	cmd := exec.CommandContext(t.Context(), node, "-e", script)
	cmd.Stdin = bytes.NewReader(w.Body.Bytes())
	out, err := cmd.CombinedOutput()
	var scripts []string
	if err != nil || json.Unmarshal(out, &scripts) != nil || len(scripts) != 2 {
		t.Fatalf("SSH script generation: %v %s", err, out)
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("syntax check requires Bash")
	}
	for _, s := range scripts {
		_, body, ok := strings.Cut(s, "<<'ARGUSWACHT_SSH'\n")
		body, _, closed := strings.Cut(body, "\nARGUSWACHT_SSH\n")
		if !ok || !closed {
			t.Fatal("incorrect terminal input framing")
		}
		for _, part := range []string{s, body} {
			check := exec.CommandContext(t.Context(), bash, "-n")
			check.Stdin = strings.NewReader(part)
			if msg, err := check.CombinedOutput(); err != nil {
				t.Fatalf("Bash syntax: %v %s", err, msg)
			}
		}
	}
	// Execute only the read-only preflight, with all system tools stubbed.
	// No sudo, user management or filesystem mutation may run in this test.
	_, body, _ := strings.Cut(scripts[1], "<<'ARGUSWACHT_SSH'\n")
	before, _, ok := strings.Cut(body, "unit=arguswacht-docker-events.service")
	if !ok || strings.Contains(before, "useradd -M") {
		t.Fatal("expected Docker preflight before account creation")
	}
	before = strings.Replace(before, "PATH=/usr/sbin:/usr/bin:/sbin:/bin", "PATH=/nonexistent", 1)
	const stubs = `
getent() { [[ $2 == systemd-journal || $1 == "$EXISTS" ]]; }
useradd() { exit 91; }
runuser() { exit 92; }
journalctl() { exit 93; }
ssh-keygen() {
  if [[ $1 == -E ]]; then printf '256 SHA256:%s host (ED25519)\n' "$FP"
  else read -r line; [[ $line == "$key" ]]; fi
}
`
	for _, tc := range []struct{ exists, fp, want string }{
		{"passwd", "B", "existiert bereits"},
		{"group", "B", "existiert bereits"},
		{"", "A", "Abweichender Hostschlüssel"},
		{"", "B", "READY"},
	} {
		cmd := exec.CommandContext(t.Context(), bash, "-s")
		cmd.Env = []string{"EXISTS=" + tc.exists, "FP=" + strings.Repeat(tc.fp, 43)}
		cmd.Stdin = strings.NewReader(stubs + before + "\necho READY\n")
		if output, err := cmd.CombinedOutput(); (err == nil) != (tc.want == "READY") || !bytes.Contains(output, []byte(tc.want)) {
			t.Fatalf("preflight %q: %v %s", tc.want, err, output)
		}
	}
}
