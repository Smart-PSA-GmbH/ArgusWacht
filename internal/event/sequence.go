// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package event

import "strings"

// SequenceToken never copies a namespace, object name or custom resource into
// a label. Explicit models retain their original service.action.outcome format.
func (e Record) SequenceToken(resourceClasses bool) string {
	action := e.Action
	if resourceClasses && e.Service == "kubernetes" {
		if !ValidKubernetes(action, e.Scope) {
			return ""
		}
		parts := strings.Split(e.Scope, "/")
		switch parts[1] {
		case "secrets":
			action += "_secrets"
		case "roles", "clusterroles", "rolebindings", "clusterrolebindings":
			action += "_rbac"
		case "pods":
			switch parts[3] {
			case "exec":
				action += "_exec"
			case "attach", "portforward", "proxy":
				action += "_session"
			default:
				action += "_pods"
			}
		default:
			action += "_other"
		}
	}
	if e.Success {
		return e.Service + "." + action + ".ok"
	}
	return e.Service + "." + action + ".failed"
}

// LegacySequenceToken projects a site label onto the vocabulary used before
// resource classes. Kubernetes verbs accepted by ValidKubernetes have no '_'.
func LegacySequenceToken(token string) string {
	if rest, ok := strings.CutPrefix(token, "kubernetes."); ok {
		action, outcome, _ := strings.Cut(rest, ".")
		if verb, _, classified := strings.Cut(action, "_"); classified {
			return "kubernetes." + verb + "." + outcome
		}
	}
	return token
}
