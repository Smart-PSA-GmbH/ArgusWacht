// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"feuerwache.local/monitor/internal/event"
)

const kubeExec = `{"apiVersion":"audit.k8s.io/v1","kind":"Event","level":"RequestResponse","auditID":"request-1","stage":"ResponseStarted","stageTimestamp":"2026-03-10T07:09:10.123456+01:00","requestReceivedTimestamp":"2026-03-10T06:09:09Z","verb":"get","user":{"username":"system:serviceaccount:ops:guard","extra":{"token":["sensitive"]}},"impersonatedUser":{"username":"sensitive"},"sourceIPs":["::ffff:192.0.2.10"],"requestURI":"/api/v1/namespaces/ops/pods/api-1/exec?command=sensitive","objectRef":{"resource":"pods","name":"api-1","namespace":"ops","subresource":"exec"},"responseStatus":{"code":101,"message":"sensitive"},"requestObject":{"username":"sensitive"},"responseObject":{"data":{"key":"sensitive"}},"annotations":{"key":"sensitive"}}`

func readKubernetes(t *testing.T, lines ...string) []event.Record {
	t.Helper()
	var got []event.Record
	watch := KubernetesStream(strings.NewReader(strings.Join(lines, "\n")))
	err := watch(context.Background(), "", func(cursor string, rec *event.Record) error {
		if cursor != "" || rec == nil {
			t.Fatal("event without a cursor expected")
		}
		got = append(got, *rec)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestKubernetesStreamingAudit(t *testing.T) {
	complete := strings.Replace(kubeExec, "ResponseStarted", "ResponseComplete", 1)
	got := readKubernetes(t, strings.Replace(kubeExec, "ResponseStarted", "RequestReceived", 1), kubeExec, complete)
	if len(got) != 1 {
		t.Fatalf("expected one session, got %d events", len(got))
	}
	r := got[0]
	if !r.Success || r.Action != "get" || r.Service != "kubernetes" || r.User != "system:serviceaccount:ops:guard" ||
		r.Scope != "ops/pods/api-1/exec" || r.IP != "192.0.2.10" || r.Time.Format(time.RFC3339Nano) != "2026-03-10T06:09:10.123456Z" {
		t.Fatalf("wrong session metadata: %+v", r)
	}
	data, err := json.Marshal(r)
	if err != nil || strings.Contains(string(data), "sensitive") || !appID.MatchString(r.ID) {
		t.Fatal("unexpected data in normalized audit event")
	}
	replayed := readKubernetes(t, complete, strings.Replace(complete, "request-1", "request-2", 1))
	if len(replayed) != 2 || replayed[0].ID != r.ID || replayed[1].ID == r.ID {
		t.Fatal("IDs should be stable per API request, independent of stage")
	}
}

func TestKubernetesAuditFilter(t *testing.T) {
	const line = `{"apiVersion":"audit.k8s.io/v1","kind":"Event","auditID":"id","stage":"ResponseComplete","requestReceivedTimestamp":"2026-03-10T06:09:09Z","sourceIPs":["203.0.113.1","192.0.2.5"],"verb":%q,"objectRef":%s,"responseStatus":{"code":%d}}`
	for _, tc := range []struct {
		verb, object string
		code         int
		scope        string
		success      bool
	}{
		{"create", `{"namespace":"ops","resource":"pods"}`, 201, "ops/pods/-/-", true},
		{"update", `{"resource":"clusterroles","name":"system:node"}`, 200, "-/clusterroles/system:node/-", true},
		{"PATCH", `{"namespace":"ops","resource":"rolebindings","name":"users"}`, 403, "ops/rolebindings/users/-", false},
		{"delete", `{"resource":"configmaps","name":"config"}`, 500, "-/configmaps/config/-", false},
		{"deletecollection", `{"resource":"jobs"}`, 202, "-/jobs/-/-", true},
		{"connect", `{"resource":"pods","subresource":"portforward"}`, 101, "-/pods/-/portforward", true},
		{"get", `{"resource":"pods","subresource":"attach"}`, 101, "-/pods/-/attach", true},
		{"get", `{"resource":"pods","subresource":"log"}`, 200, "-/pods/-/log", true},
		{"get", `{"resource":"nodes","subresource":"proxy"}`, 200, "-/nodes/-/proxy", true},
		{"get", `{"resource":"secrets","name":"key"}`, 200, "-/secrets/key/-", true},
		{"list", `{"resource":"secrets"}`, 200, "-/secrets/-/-", true},
		{"watch", `{"resource":"secrets"}`, 200, "-/secrets/-/-", true},
		{"get", `{"resource":"pods"}`, 403, "-/pods/-/-", false},
		{"list", `{"resource":"pods"}`, 401, "-/pods/-/-", false},
		{"get", `{"resource":"pods"}`, 200, "", false},
		{"watch", `{"resource":"deployments"}`, 200, "", false},
		{"get", `{"resource":"secrets"}`, 101, "", false},
		{"create", `{"resource":"pods"}`, 302, "", false},
		{"create", `{"resource":"pods"}`, 0, "", false},
		{"create", `{"resource":"pods","name":"pod/exec"}`, 201, "", false},
		{"create", `{"resource":"pods","name":"` + strings.Repeat("x", 512) + `"}`, 201, "", false},
		{"create", `{}`, 201, "", false},
		{"other", `{"resource":"secrets"}`, 200, "", false},
	} {
		got := readKubernetes(t, fmt.Sprintf(line, tc.verb, tc.object, tc.code))
		if tc.scope == "" {
			if len(got) != 0 {
				t.Errorf("unexpected event for %+v", tc)
			}
			continue
		}
		if len(got) != 1 || got[0].Scope != tc.scope || got[0].Action != strings.ToLower(tc.verb) ||
			got[0].Success != tc.success || got[0].IP != "" || got[0].Time.Format(time.RFC3339) != "2026-03-10T06:09:09Z" {
			t.Errorf("%+v yielded %+v", tc, got)
		}
	}
}

func TestKubernetesAmbiguousOrIncomplete(t *testing.T) {
	for _, line := range []string{
		strings.Replace(kubeExec, `"code":101,`, "", 1),
		strings.Replace(kubeExec, `"code":101`, `"code":200,"status":"Failure"`, 1),
		strings.Replace(kubeExec, `"code":101`, `"code":403,"status":"Success"`, 1),
		strings.Replace(kubeExec, "ResponseStarted", "Panic", 1),
	} {
		if got := readKubernetes(t, line); len(got) > 0 {
			t.Fatal("ambiguous response reported as access")
		}
	}
	for _, ip := range []string{"invalid", "fe80::1%eth1", "::"} {
		got := readKubernetes(t, strings.Replace(kubeExec, "::ffff:192.0.2.10", ip, 1))
		if len(got) != 1 || got[0].IP != "" {
			t.Fatal("invalid source address retained")
		}
	}
}

func TestKubernetesStreamStopsSafely(t *testing.T) {
	for _, line := range []string{
		"sensitive", "null", kubeExec + "{}", kubeExec + "\xff", strings.Repeat("sensitive", 500000),
		strings.Replace(kubeExec, "request-1", "", 1),
		strings.Replace(kubeExec, `"code":101`, `"code":403,"co\u0064e":101`, 1),
		strings.Replace(kubeExec, `"responseStatus":`, `"responseStatus":{"code":403},"responseStatus":`, 1),
		strings.Replace(kubeExec, "audit.k8s.io/v1", "other", 1),
	} {
		err := KubernetesStream(strings.NewReader(line))(context.Background(), "", func(string, *event.Record) error {
			t.Fatal("malformed audit event emitted")
			return nil
		})
		if err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatal("missing or unsafe stream error")
		}
	}
	watch := KubernetesStream(strings.NewReader(kubeExec + "\n" + kubeExec))
	if err := watch(context.Background(), "offset", nil); err == nil {
		t.Fatal("unexpected cursor accepted")
	}
	sentinel := errors.New("delivery failed")
	if err := watch(context.Background(), "", func(string, *event.Record) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatal("delivery error lost")
	}
	r, w := io.Pipe()
	defer w.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- KubernetesStream(r)(ctx, "", nil) }()
	if _, err := w.Write([]byte("{")); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("blocked on canceled stream")
	}
}
