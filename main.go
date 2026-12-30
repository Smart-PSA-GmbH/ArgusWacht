// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"feuerwache.local/monitor/internal/behavior"
	"feuerwache.local/monitor/internal/console"
	"feuerwache.local/monitor/internal/control"
	"feuerwache.local/monitor/internal/directory"
	"feuerwache.local/monitor/internal/event"
	"feuerwache.local/monitor/internal/gpu"
	"feuerwache.local/monitor/internal/identity"
	"feuerwache.local/monitor/internal/incidents"
	"feuerwache.local/monitor/internal/lanalarm"
	"feuerwache.local/monitor/internal/link"
	"feuerwache.local/monitor/internal/localai"
	"feuerwache.local/monitor/internal/meshstick"
	"feuerwache.local/monitor/internal/monitor"
	"feuerwache.local/monitor/internal/pairing"
	"feuerwache.local/monitor/internal/policy"
	"feuerwache.local/monitor/internal/provider"
	"feuerwache.local/monitor/internal/remote"
	"feuerwache.local/monitor/internal/sequence"
	"feuerwache.local/monitor/internal/source"
	"feuerwache.local/monitor/internal/spectrum"
	"feuerwache.local/monitor/internal/transformer"
	"feuerwache.local/monitor/internal/updates"
)

//go:embed examples/policy.json
var example []byte

//go:embed examples/transformer/model.json
var demoWeights []byte

//go:embed examples/transformer/train.txt
var demoSequences []byte

const usage = `Aufruf: monitor <Aktion> [Optionen]
  setup      Webassistent für Zentrale oder Client (auch ohne Argumente)
  install    Installation mit optionaler Dienstregistrierung im Terminal
  update-server  Programm der Linux-Zentrale sichern und ersetzen
  reset-password  Passwort eines Kontos lokal auf der Zentrale zurücksetzen
  version    Version und Zielplattform anzeigen
  container  Docker mit ARGUSWACHT_LAN_IP starten
  start      Die eingerichtete Rolle aus dem Programmordner starten
  demo       Beispieldaten lokal prüfen, optional mit -web 8787
  meshstick-check  USB-Anschlüsse passender Meshsticks anzeigen
  gpu-check  GPU und Rechengenauigkeit lokal prüfen, ohne Einstellungen zu ändern
  ai-check   Lokales KI-Training mit getrennten synthetischen Prüffällen
  train      Eigenen Ereignis-Transformer lokal trainieren und testen
  init       Zertifikate für die Zentrale und jeden Rechner erzeugen
  serve      Zentrale und lokale Weboberfläche starten
  collect    Auf einem Linux- oder Windows-Rechner Ereignisse erfassen
Details mit monitor <Aktion> -h`

func main() {
	ctx := context.Background()
	// Keep Ctrl+C available while the installer waits for terminal input.
	if len(os.Args) < 2 || (os.Args[1] != "install" && os.Args[1] != "_gpu-worker") {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
	}
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return firstStart(ctx, nil, out)
	}
	if args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		return nil
	}
	switch args[0] {
	case "_updated-server":
		return updatedServer(ctx, args[1:], out)
	case "_updated-client":
		return updatedClient(ctx, args[1:], out)
	case "version", "--version":
		printVersion(out)
		return nil
	case "setup":
		return firstStart(ctx, args[1:], out)
	case "container", "healthcheck":
		return containerCommand(ctx, args, out)
	case "install":
		return install(args[1:], os.Stdin, out, runtime.GOOS)
	case "update-server":
		return updateServer(ctx, args[1:], out)
	case "reset-password":
		err := resetPassword(ctx, args[1:], out, readNewPassword)
		if errors.Is(err, context.Canceled) {
			return errors.New("Passwort-Reset abgebrochen. Keine Änderung vorgenommen")
		}
		return err
	case "start":
		return startInstallation(ctx, args[1:], out)
	case "_gpu-worker":
		return gpu.Worker(os.Stdin, out)
	case "meshstick-check":
		if len(args) != 1 {
			return errors.New("meshstick-check benötigt keine Parameter")
		}
		ports, err := meshstick.Devices()
		if err != nil {
			return err
		}
		if len(ports) == 0 {
			fmt.Fprintln(out, "Kein Meshstick mit USB-Kennung 1a86:5512 gefunden.")
		}
		for _, p := range ports {
			fmt.Fprintln(out, p)
		}
		return nil
	case "gpu-check":
		if len(args) != 1 {
			return errors.New("gpu-check benötigt keine Parameter")
		}
		name, err := gpu.Check(ctx)
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "GPU geprüft · %s · OpenCL · Modellvergleich mit CPU bestanden\n", name)
		return nil
	case "ai-check":
		return checkAI(ctx, args[1:], out)
	case "train":
		return train(ctx, args[1:], out)
	}
	return runCommand(ctx, args, out, nil)
}

type installedServer struct {
	updater console.ServerUpdater
	webIP   string
	bridge  bool
	owner   string
	ready   func()
}

// Keep diagnostic details in the local, access-controlled console. Avoid
// duplicating personal identifiers in systemd, launchd or container logs.
func serviceLogger(out io.Writer, logs *console.Logs) *slog.Logger {
	options := &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		switch a.Key {
		case "account", "ip", "ip_public", "ip_country", "ip_country_edition", "client_id", "device", "ssh_key", "scope", "payload":
			return slog.Attr{}
		}
		return a
	}}
	return slog.New(slog.NewMultiHandler(slog.NewJSONHandler(out, options), slog.NewJSONHandler(logs, nil)))
}

func runCommand(ctx context.Context, args []string, out io.Writer, installed *installedServer) (runErr error) {
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.SetOutput(out)
	var path, server, dir, listen, cursor, state, kind, file, corpus, origin, webIP, modelPath, directoryPath, profilesPath string
	var port int
	var sources string
	var windowsService bool
	var logs console.Logs
	log := serviceLogger(out, &logs)
	switch args[0] {
	case "init", "serve":
		f.StringVar(&path, "config", "policy.json", "Statische Freigaben, leer für reine Webverwaltung")
	case "demo":
		// All input is synthetic and the CLI demo shows the sample payloads.
		log = slog.New(slog.NewJSONHandler(io.MultiWriter(out, &logs), nil))
	case "collect":
	default:
		return errors.New(usage)
	}
	switch args[0] {
	case "init":
		f.StringVar(&dir, "out", "private", "Neues Verzeichnis für Zertifikate")
		f.StringVar(&server, "server", "", "DNS-Name oder IP der Zentrale ohne Port")
	case "serve":
		f.StringVar(&listen, "listen", "127.0.0.1:9443", "Empfang für Sammler mit mTLS")
		f.StringVar(&dir, "identity", "private/server", "Zertifikate der Zentrale")
		f.StringVar(&state, "state", "state", "Lokale Einstellungen, Ereignisdatenbank und Versandbelege")
		f.StringVar(&directoryPath, "directory", "", "Optionale lokale Konfiguration für Kontoverzeichnisse")
		f.StringVar(&origin, "relay-origin", "", "Optionaler HTTP(S)-Relay mit Schema, Host und ggf. Port")
		f.IntVar(&port, "web", 8787, "Verwaltungsport")
		f.StringVar(&webIP, "web-ip", "", "Optional per HTTPS an eine private LAN-IP des Serverzertifikats binden")
	case "demo":
		f.IntVar(&port, "web", 0, "Webdemo optional auf lokalem Port starten")
	case "collect":
		f.StringVar(&dir, "identity", "identity", "Eigene Sammler-Zertifikate")
		f.StringVar(&cursor, "cursor", "", "Leseposition, Standard state/<Quelle>.cursor")
		f.StringVar(&server, "server", "", "Zentrale als Host:Port")
		f.StringVar(&kind, "source", "native", "native, fail2ban, ipban, json, keycloak, mqtt, docker, kubernetes, nginx oder apache")
		f.StringVar(&sources, "sources", "", "Ein Dienst für mehrere lokale Quellen, z. B. native,docker,mqtt. Die Zentrale schaltet die zugelassenen Quellen einzeln.")
		f.BoolVar(&windowsService, "windows-service", false, "Gemeinsamen Sammler über die Windows-Dienstverwaltung starten")
		f.StringVar(&file, "log", "", "Logdatei für fail2ban, ipban oder Mosquitto (mqtt)")
	}
	if args[0] == "serve" || args[0] == "demo" {
		f.StringVar(&modelPath, "model", "", "Trainierte Transformer-Datei, mit -training für Hybridbetrieb")
		f.StringVar(&corpus, "training", "", "Geprüfte Normalfolgen für das Häufigkeitsmodell, mit -model für Hybridbetrieb")
	}
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return errors.New("unerwartete Argumente")
	}
	if args[0] == "collect" {
		var grouped, single bool
		f.Visit(func(option *flag.Flag) {
			switch option.Name {
			case "sources":
				grouped = true
			case "source", "cursor", "log":
				single = true
			}
		})
		if grouped {
			if single {
				return errors.New("-sources kann nicht mit -source, -cursor oder -log kombiniert werden")
			}
			group := collectorGroup{dir: dir, server: server, list: sources, state: filepath.Join("state", "group")}
			if windowsService {
				return runWindowsCollector(group)
			}
			return group.run(ctx, log, func() {})
		}
		if windowsService {
			return errors.New("Der Windows-Dienst benötigt eine lokale Auswahl mit -sources")
		}
		return collect(ctx, log, dir, cursor, server, kind, file)
	}
	isDemo := args[0] == "demo"
	var hosts policy.Hosts
	var err error
	var settings, receipts, status string
	if isDemo {
		hosts, err = policy.Read(bytes.NewReader(example))
		if err == nil && port != 0 {
			hosts["wache-demo"] = policy.Host{Name: "wache-demo", Platform: "windows", Detection: "adaptive", Collectors: []string{"native", "mqtt", "keycloak", "nginx", "apache"}, Critical: true}
		}
	} else {
		hosts = make(policy.Hosts)
		if path != "" {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			hosts, err = policy.Read(bytes.NewReader(data))
		}
		settings = filepath.Join(state, "settings.json")
		receipts = filepath.Join(state, "alerts")
		status = filepath.Join(state, "status.json")
		profilesPath = filepath.Join(state, "behavior.json")
	}
	if err != nil {
		return err
	}
	if args[0] == "init" {
		names := make([]string, 0, len(hosts))
		for name := range hosts {
			names = append(names, name)
		}
		if err := identity.Provision(dir, server, names); err != nil {
			return err
		}
		log.Info("Zertifikate erstellt", "directory", dir, "hosts", len(hosts), "server", server)
		return nil
	}
	var learning console.Learning
	learning.DockerRotation = dockerRotate
	var tlsConfig *tls.Config
	if !isDemo {
		tlsConfig, err = identity.Server(dir)
		if err != nil {
			return err
		}
		learning.Users, err = openAccounts(state, installed)
		if err != nil {
			return err
		}
		defer func() { runErr = errors.Join(runErr, learning.Users.Close()) }()
		if installed != nil {
			learning.RetirePassword = func() error { return retireInitialPassword(filepath.Dir(state)) }
		}
	}
	var device *gpu.Engine
	if gpu.Supported && !isDemo && (corpus == "" || modelPath != "") {
		device, err = gpu.New(state)
		if err != nil {
			log.Error("GPU-Einstellung nicht lesbar. CPU wird verwendet.")
		} else {
			defer device.Close()
		}
	}
	model, err := detectorsWithDevice(modelPath, corpus, isDemo, device)
	if err != nil {
		return err
	}
	cfg, err := control.Open(settings, hosts, origin, isDemo)
	if err != nil {
		return err
	}
	profiles, err := behavior.Open(profilesPath)
	if err != nil {
		return err
	}
	accounts, err := directory.Open(directoryPath, log)
	if err != nil {
		return err
	}
	if err := profiles.Flush(cfg.Hosts); err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, profiles.Flush(cfg.Hosts)) }()
	learning.Store, learning.Directory, learning.GPU = profiles, accounts != nil, device
	learning.Spectrum, err = spectrum.Open(state, isDemo, cfg.SpectrumTargets, log)
	if err != nil {
		log.Error("Funküberwachung nicht verfügbar", "error", err)
	}
	learning.Providers, err = provider.Open(state, isDemo)
	if err != nil {
		log.Error("Anbieterstatus nicht verfügbar", "error", err)
	}
	if model != nil {
		learning.Model = model.Name()
		log.Info("Lokale Ereignisanalyse aktiv", "model", model.Name(), "context", model.ContextSize())
	} else if !isDemo {
		learning.AI, err = localai.Open(state)
		if err != nil {
			learning.AIError = true
			learning.GPU = nil
			if device != nil {
				device.Close()
			}
			log.Error("Lokale KI nicht verfügbar. Alarmregeln bleiben aktiv.", "error", err)
		} else {
			if device != nil {
				learning.AI.UseDevice(device)
			}
			model = learning.AI
		}
	}
	m, err := monitor.NewWithBehavior(cfg, log, receipts, cfg, model, profiles, accounts)
	if err != nil {
		return err
	}
	if isDemo {
		if err := demo(ctx, m, log); err != nil || port == 0 {
			return err
		}
		if err := adaptiveDemo(ctx, m); err != nil {
			return err
		}
	}
	if port < 1 || port > 65535 {
		return errors.New("ungültiger Web-Port")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var servers []*http.Server
	var serverCA []byte
	var collectorAddress string
	var contact func(string, string)
	var outages *monitor.Outages
	var archive *incidents.Store
	bridge := installed != nil && installed.bridge
	if !isDemo {
		collectorAddress = clientAddress(listen, tlsConfig)
		serverCA, err = os.ReadFile(filepath.Join(dir, "ca.pem"))
		if err != nil {
			return err
		}
		if bridge {
			listen = "0.0.0.0:9443"
		}
		ingress := newServer(listen, nil)
		ingress.TLSConfig = identity.Dynamic(tlsConfig, cfg.Certificates)
		servers = append(servers, ingress)
		log.Info("Lokale Zentrale", "listen", listen, "hosts", len(cfg.Hosts()), "groupalarm_live", cfg.View().Enabled, "sequence_model", model != nil)
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	scheme, lanHost := "http://", ""
	var webTLS *tls.Config
	if webIP != "" {
		webTLS, err = lanTLS(webIP, servers[0].TLSConfig)
		if err != nil {
			return err
		}
		addr = net.JoinHostPort(webIP, strconv.Itoa(port))
		scheme, lanHost = "https://", addr
	}
	web := newServer(addr, nil)
	if bridge {
		web.Addr = "0.0.0.0:8788"
	}
	web.TLSConfig = webTLS
	servers = append(servers, web)
	var extra *http.Server
	var extraHost string
	if installed != nil && installed.webIP != "" {
		extra, extraHost, err = installedWebServer(installed.webIP, listen, port, tlsConfig)
		if err != nil {
			return err
		}
		servers = append(servers, extra)
	}
	// Bind all ports before serving requests or reporting readiness. A local
	// DNS entry for the machine's own name may resolve to a loopback address.
	var listeners []net.Listener
	for _, s := range servers {
		ln, err := net.Listen("tcp", s.Addr)
		if err != nil {
			return err
		}
		defer ln.Close()
		if !isDemo && s == servers[0] {
			if !bridge && !ln.Addr().(*net.TCPAddr).IP.IsGlobalUnicast() {
				collectorAddress = ""
			}
			if installed != nil && collectorAddress == "" {
				return errors.New("Die Client-Adresse muss bei diesem Server auf eine eigene Netzwerkadresse zeigen und zum Zertifikat passen")
			}
		}
		listeners = append(listeners, ln)
	}
	if !isDemo {
		if collectorAddress != "" && learning.Users != nil {
			learning.Pairing, err = pairing.Attach(ctx, servers[0], cfg, collectorAddress, serverCA)
			if err != nil {
				log.Warn("Client-Kopplung nicht verfügbar", "error", err)
			}
		}
		archive, err = incidents.Open(state)
		if err != nil {
			return err
		}
		defer func() { runErr = errors.Join(runErr, archive.Close()) }()
		if err := archive.Receipts(receipts, time.Now()); err != nil {
			return fmt.Errorf("Versandbelege abgleichen: %w", err)
		}
		if err := m.Attach(archive); err != nil {
			return fmt.Errorf("Ereignisverlauf wiederherstellen: %w", err)
		}
		learning.Archive = archive
		if learning.AI != nil {
			trainingContext, stopTraining := context.WithCancel(ctx)
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				learning.AI.Run(trainingContext, archive)
			}()
			defer func() { stopTraining(); <-finished }()
		}
		outages, err = m.NewOutages(cfg)
		if err != nil {
			return fmt.Errorf("Verfügbarkeitsüberwachung wiederherstellen: %w", err)
		}
		learning.Outages = outages.View
		var mobile *lanalarm.Hub
		var mobileErr error
		if bridge {
			mobile, mobileErr = lanalarm.OpenBridge(state, log, webIP)
		} else {
			mobile, mobileErr = lanalarm.Open(state, log)
		}
		if mobileErr != nil {
			log.Error("Lokale App-Alarmierung nicht verfügbar", "error", mobileErr)
		} else {
			defer mobile.Close()
			m.Local = mobile
			learning.Mobile = mobile
		}
		servers[0].Handler, contact = link.HandlerWithHost(ctx, cfg, m.Process, log, status, outages.Contact, m.SourceStatus)
		if collectorAddress != "" && learning.Users != nil {
			learning.Updates = updates.Open(state, cfg)
			learning.Updates.StartOfficial(ctx, strings.TrimSpace(versionFile))
			if installed != nil {
				learning.ServerUpdates = installed.updater
			}
		}
		servers[0].Handler = collectorRoutes(servers[0].Handler, cfg, learning.Spectrum, learning.Updates)
	}
	if extra != nil {
		learning.AppAccess = console.NewAppAccess(learning.Users, extraHost, extra.TLSConfig.Certificates[0].Certificate[0])
	} else if webTLS != nil {
		learning.AppAccess = console.NewAppAccess(learning.Users, lanHost, webTLS.Certificates[0].Certificate[0])
	}
	learning.AppAccess.BindAlarms(learning.Mobile)
	web.Handler = console.HandlerWithLearning(serverCA, cfg, &logs, status, "", log, learning, collectorAddress, lanHost)
	if extra != nil {
		extra.Handler = console.HandlerWithLearning(serverCA, cfg, &logs, status, "", log, learning, collectorAddress, extraHost)
		log.Info("Webverwaltung im LAN", "url", "https://"+extraHost, "bind", extra.Addr)
	}
	done := make(chan error, len(servers))
	for i, s := range servers {
		ln := listeners[i]
		go func() {
			if s.TLSConfig != nil {
				done <- s.ServeTLS(ln, "", "")
			} else {
				done <- s.Serve(ln)
			}
		}()
	}
	if !isDemo {
		if radio := learning.Spectrum; radio != nil {
			stopped := make(chan struct{})
			go func() {
				defer close(stopped)
				radio.Run(ctx, m.SpectrumStatus)
			}()
			defer func() { cancel(); <-stopped }()
			defer startReceiver(ctx, log, func(ctx context.Context, report spectrum.Report) (spectrum.Plan, error) {
				return radio.Exchange(spectrum.Central, 0, report)
			})()
		}
		if providers := learning.Providers; providers != nil {
			closed := make(chan struct{})
			go func() {
				defer close(closed)
				providers.Run(ctx, m.ProviderStatus, func() time.Duration {
					return time.Duration(cfg.Rules().Get("provider_escalation").Threshold) * time.Minute
				})
			}()
			defer func() { cancel(); <-closed }()
		}
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			outages.Run(ctx)
		}()
		defer func() { cancel(); <-finished }()
		exited := make(chan struct{})
		go func() {
			defer close(exited)
			accounts.Run(ctx)
		}()
		defer func() { cancel(); <-exited }()
		stopped := make(chan struct{})
		go func() {
			defer close(stopped)
			remote.Run(ctx, cfg, filepath.Join(state, "remote"), m.Process, contact, log, outages.Contact)
		}()
		defer func() { cancel(); <-stopped }()
	}
	log.Info("Weboberfläche bereit", "url", scheme+addr, "demo", isDemo)
	if installed != nil {
		installed.ready()
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	nextPrune := time.Now().Add(15 * time.Minute)
	nextReceipts := time.Now().Add(24 * time.Hour)
wait:
	for {
		select {
		case err = <-done:
			break wait
		case <-ctx.Done():
			break wait
		case now := <-ticker.C:
			if learning.Mobile != nil {
				learning.Mobile.Tick()
			}
			m.PruneWeb(now)
			logs.Prune(now)
			if archive != nil && !now.Before(nextPrune) {
				if err := archive.Prune(now); err != nil {
					log.Error("Ereignisdatenbank konnte nicht bereinigt werden", "error", err)
				}
				nextPrune = now.Add(15 * time.Minute)
			}
			if archive != nil && !now.Before(nextReceipts) {
				if err := archive.Receipts(receipts, now); err != nil {
					log.Error("Versandbelege konnten nicht abgeglichen werden", "error", err)
				} else {
					m.WarnMissingReceipts(now.Add(-time.Minute))
				}
				nextReceipts = now.Add(24 * time.Hour)
			}
			if err := profiles.Flush(cfg.Hosts); err != nil {
				log.Error("Lernprofile konnten nicht gespeichert werden")
			}
		}
	}
	cancel()
	for _, s := range servers {
		err = errors.Join(err, s.Shutdown(context.Background()))
	}
	return err
}

// Explicit inputs override learning from the local archive. Never substitute
// synthetic examples for missing or invalid operational weights.
func loadDetectors(modelPath, corpus string, demo bool) (monitor.Scorer, error) {
	return detectorsWithDevice(modelPath, corpus, demo, nil)
}

func detectorsWithDevice(modelPath, corpus string, demo bool, device *gpu.Engine) (monitor.Scorer, error) {
	var neural, frequency monitor.Scorer
	var err error
	if demo && modelPath == "" && corpus == "" {
		neural, err = transformer.Load(bytes.NewReader(demoWeights))
		if err != nil {
			return nil, err
		}
		frequency, err = sequence.Train(bytes.NewReader(demoSequences))
		if err != nil {
			return nil, err
		}
	} else {
		if modelPath != "" {
			neural, err = loadModel(modelPath)
			if err != nil {
				return nil, fmt.Errorf("Transformer laden: %w", err)
			}
		}
		if corpus != "" {
			file, err := os.Open(corpus)
			if err != nil {
				return nil, err
			}
			defer file.Close()
			frequency, err = sequence.Train(file)
			if err != nil {
				return nil, fmt.Errorf("Häufigkeitsmodell laden: %w", err)
			}
		}
	}
	if device != nil && !demo {
		if model, ok := neural.(*transformer.Model); ok {
			neural = model.WithDevice(device, monitor.UnusualThreshold)
		}
	}
	return monitor.Combine(neural, frequency), nil
}

// Browser administration and collector authentication use separate listeners.
func lanTLS(host string, ingress *tls.Config) (*tls.Config, error) {
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsPrivate() || ip.Zone() != "" || ip.Is4In6() || host != ip.String() {
		return nil, errors.New("für -web-ip eine private, lokale IP-Adresse angeben")
	}
	cert, err := x509.ParseCertificate(ingress.Certificates[0].Certificate[0])
	if err != nil || cert.VerifyHostname(host) != nil {
		return nil, errors.New("die Web-IP ist nicht im Serverzertifikat enthalten")
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, Certificates: ingress.Certificates}, nil
}

// Reserve the update namespace before matching platform-dependent paths.
// On a single ServeMux /v1/updates/ and POST /v1/{platform}/spectrum
// overlap without either taking precedence, so registration would panic.
func collectorRoutes(base http.Handler, cfg *control.Control, radio *spectrum.Monitor, hub *updates.Hub) http.Handler {
	if radio != nil {
		platform := http.NewServeMux()
		platform.HandleFunc("POST /v1/{platform}/spectrum", link.SpectrumHandler(cfg, radio))
		platform.Handle("/", base)
		base = platform
	}
	if hub == nil {
		return base
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/updates/", hub)
	mux.HandleFunc("GET /v1/linux/sources", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.TLS != nil && len(r.TLS.VerifiedChains) > 0 && len(r.TLS.VerifiedChains[0]) > 0 {
			leaf := r.TLS.VerifiedChains[0][0]
			hub.ObserveDocker(leaf.Subject.CommonName, leaf.Raw, r.Header.Get(link.DockerStatusHeader))
		}
		base.ServeHTTP(w, r)
	})
	mux.Handle("/", base)
	return mux
}

func newServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 8192}
}

func collect(ctx context.Context, log *slog.Logger, dir, cursor, server, kind, file string) error {
	if event.IsWeb(kind) {
		if file != "" {
			return errors.New("Nginx und Apache lesen access.log und error.log an festen Pfaden. -log weglassen")
		}
		group := collectorGroup{dir: dir, server: server, list: kind, state: "state", cursor: cursor}
		return group.run(ctx, log, func() {})
	}
	cfg, err := identity.Client(dir)
	if err != nil {
		return err
	}
	client, err := link.NewClient(server, runtime.GOOS, kind, cfg)
	if err != nil {
		return err
	}
	if cursor == "" {
		cursor = filepath.Join("state", kind+".cursor")
	}
	var watch link.Watch
	switch kind {
	case "native":
		watch = source.WatchLinux
		if runtime.GOOS == "windows" {
			watch = source.WatchWindows
		}
	case "fail2ban", "ipban":
		if file == "" {
			return errors.New("Pfad zum Sperrprotokoll mit -log angeben")
		}
		watch = source.BanLog(kind, file)
	case "mqtt":
		if file != "" {
			watch = source.MosquittoLog(file)
		} else {
			watch = source.ApplicationStream(kind, os.Stdin)
			cursor = ""
		}
	case "docker":
		watch = source.DockerStream(os.Stdin)
		cursor = ""
	case "kubernetes":
		watch = source.KubernetesStream(os.Stdin)
		cursor = ""
	case "json", "keycloak":
		watch = source.ApplicationStream(kind, os.Stdin)
		cursor = ""
	}
	if os.Getenv("ARGUSWACHT_MESHSTICK") == "1" {
		defer startReceiver(ctx, log, client.Spectrum)()
	}
	return client.Collect(ctx, cursor, watch, log)
}
