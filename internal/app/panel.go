// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package app wires the modules of panel and agent and runs their start-up
// sequence (Architecture 5.4).
package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NightDragon1/rconductor/internal/accounts"
	"github.com/NightDragon1/rconductor/internal/agenthub"
	agentadmin "github.com/NightDragon1/rconductor/internal/agents"
	"github.com/NightDragon1/rconductor/internal/agentview"
	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/auth/password"
	"github.com/NightDragon1/rconductor/internal/buildinfo"
	"github.com/NightDragon1/rconductor/internal/cache"
	"github.com/NightDragon1/rconductor/internal/commands"
	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/connmgr"
	"github.com/NightDragon1/rconductor/internal/diag"
	eventbus "github.com/NightDragon1/rconductor/internal/events"
	"github.com/NightDragon1/rconductor/internal/features"
	"github.com/NightDragon1/rconductor/internal/feed"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/logmask"
	"github.com/NightDragon1/rconductor/internal/mail"
	"github.com/NightDragon1/rconductor/internal/memlimit"
	"github.com/NightDragon1/rconductor/internal/netlimit"
	"github.com/NightDragon1/rconductor/internal/ops/backup"
	"github.com/NightDragon1/rconductor/internal/ops/cleanup"
	"github.com/NightDragon1/rconductor/internal/ops/keys"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/profiles"
	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/battleye"
	"github.com/NightDragon1/rconductor/internal/rcon/httpapi"
	"github.com/NightDragon1/rconductor/internal/rcon/source"
	"github.com/NightDragon1/rconductor/internal/rcon/telnet"
	"github.com/NightDragon1/rconductor/internal/rcon/webrcon"
	"github.com/NightDragon1/rconductor/internal/servers"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/secret"
	"github.com/NightDragon1/rconductor/internal/syslog"
	"github.com/NightDragon1/rconductor/internal/users"
	"github.com/NightDragon1/rconductor/internal/web"
	"github.com/NightDragon1/rconductor/internal/zones"
	builtinprofiles "github.com/NightDragon1/rconductor/profiles"
)

// PanelOptions are optional hooks for RunPanel.
type PanelOptions struct {
	// UI serves the embedded web interface.
	UI http.Handler
	// Ready is called with the bound web address once the panel serves.
	Ready func(httpAddr net.Addr)
	// AgentReady is called with the bound agent port before Ready.
	AgentReady func(agentAddr net.Addr)
	// Console receives the one-time initial password of the emergency
	// admin (AUTH-007), apart from the event log; nil means os.Stderr.
	Console io.Writer
	// HashParams override the Argon2id cost, for tests only.
	HashParams *password.Params
	// Now is the clock of deadlines and jobs; nil means time.Now. For
	// tests only.
	Now func() time.Time
	// MailSink receives the mails the panel sends, in place of SMTP, for
	// tests only.
	MailSink func(to, subject, body string)
	// Hooks gives tests a hand on the background jobs; RunPanel fills it.
	Hooks *TestHooks
}

// TestHooks run a background job at once, for tests with a test clock.
type TestHooks struct {
	// RunAccounts runs the job of accounts without assignment (ROLE-017).
	RunAccounts func(ctx context.Context) error
}

// RunPanel starts the panel and blocks until ctx ends: migrations (with a
// backup first), master key, backup schedule, web port. Errors are logged
// and returned.
func RunPanel(ctx context.Context, cfg config.Panel, out io.Writer, opts PanelOptions) error {
	logs := logging.New(out, "panel", cfg.Log)
	// The system log (D-091) gets every event from info up; stdout stays.
	sink := syslog.NewSink()
	logs.Also(sink)
	root := logs.Root()
	audit.SetLostLog(root)
	defer context.AfterFunc(ctx, audit.Stop)()
	memlimit.Apply(root)
	for _, line := range buildinfo.Banner("Panel") {
		root.Info(line)
	}
	root.Info("starting", logging.Event(logging.AppStart), slog.String(logging.KeyVersion, buildinfo.Version),
		slog.String("commit", buildinfo.Commit), slog.String("build_date", buildinfo.BuildDate))

	err := runPanel(ctx, cfg, logs, sink, opts)
	if err != nil {
		root.Error("panel stopped with error", slog.Any("err", err))
	}
	return err
}

func runPanel(ctx context.Context, cfg config.Panel, logs *logging.Factory, sink *syslog.Sink, opts PanelOptions) error {
	dbLog := logs.Module("db")
	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer func() { _ = st.Close() }()

	backups := backup.New(st.DB, cfg.BackupDir, logs.Module("backup"))
	backups.RemovePartial()
	if _, err := st.Migrate(ctx, dbLog, store.MigrateOptions{
		BeforeMigrate: backup.BeforeMigrate(st, backups),
	}); err != nil {
		return err
	}

	masterKey, err := keys.LoadOrCreate(logs.Module("keys"), keys.Options{
		SecretsDir: cfg.SecretsDir,
		File:       cfg.MasterKeyFile,
		Forbidden:  []string{cfg.DataDir, cfg.BackupDir},
	})
	if err != nil {
		return err
	}
	box, err := secret.New(masterKey.Bytes())
	if err != nil {
		return err
	}

	if err := backup.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	if err := auth.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	if err := perm.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	if err := users.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	if err := users.EnsureAuditDefaults(ctx, st); err != nil {
		return err
	}
	if err := features.Default().EnsureDefaults(ctx, st); err != nil {
		return err
	}
	if err := profiles.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	if err := agentview.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	if err := mail.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	// Catalog import before serving (Architecture 5.4), then on every change.
	importer := profiles.NewImporter(st, logs.Module("profiles"), builtinprofiles.FS(), filepath.Join(cfg.DataDir, "profiles"))
	// Container logs are masked before they leave the panel; the API and
	// the masking share the settings, so a change applies at once, and a
	// changed profile or server makes its patterns be read again (UI-022).
	maskSettings := logmask.NewSettings(st, box, logs.Module("logmask"))
	masking := logmask.NewProvider(ctx, maskSettings, logs.Module("logmask"))
	importer.OnImported(masking.ProfilesChanged)
	sctx, stopSink := context.WithCancel(ctx)
	sinkDone := make(chan struct{})
	go func() { sink.Run(sctx, st, masking.Always(), logs.Module("syslog"), time.Now); close(sinkDone) }()
	defer func() { stopSink(); <-sinkDone }()
	if err := importer.Sync(ctx); err != nil {
		return err
	}

	params := password.Default
	if opts.HashParams != nil {
		params = *opts.HashParams
	}
	hasher, err := password.NewHasher(params, cfg.HashConcurrency, password.DefaultWait)
	if err != nil {
		return err
	}
	console := opts.Console
	if console == nil {
		console = os.Stderr
	}
	authLog := logs.Module("auth")
	if err := auth.EnsureEmergencyAdmin(ctx, st, hasher,
		auth.EmergencyOptions{Enabled: cfg.EmergencyAdmin, Reset: cfg.EmergencyAdminReset}, authLog, console); err != nil {
		return err
	}
	authSvc := auth.NewService(st, hasher, authLog, cfg.EmergencyAdmin)
	// Second factor with recovery by mail (AUTH-008, NFR-017); the link
	// needs the public URL, a link from the request could name any host.
	mailSvc := mail.NewService(st, box, logs.Module("mail"))
	if opts.Now != nil {
		mailSvc.UseClock(opts.Now)
	}
	if opts.MailSink != nil {
		mailSvc.UseSink(opts.MailSink)
	}
	linkBase := ""
	if cfg.PublicURL != nil {
		linkBase = cfg.PublicURL.String()
	}
	secondFactor := auth.SecondFactor{Box: box, Mail: mailSvc, LinkBase: linkBase}
	clock := opts.Now
	if clock == nil {
		clock = time.Now
	}
	// A new address waits for its link (AUTH-012).
	secondFactor.EmailConfirm = &auth.EmailConfirm{
		Send: mailSvc.SendEmailConfirm, Configured: mailSvc.Configured, Now: clock,
		Lifetime: func(ctx context.Context) time.Duration {
			return users.EmailConfirmLifetime(ctx, st, logs.Module("users"))
		},
	}
	authSvc.SetSecondFactor(secondFactor)
	defer authSvc.WaitMail()
	if err := auth.EnsureSecondFactorDefaults(ctx, st); err != nil {
		return err
	}
	checker := perm.NewChecker(st, logs.Module("perm"))
	userSvc := users.NewService(st, checker, logs.Module("users"), authSvc.RevokeUser)
	userSvc.UseFeatures(features.Default())
	if opts.Now != nil {
		userSvc.SetClock(opts.Now)
	}
	// The structure of zones and areas (Design 9.8) for the assignments.
	zoneSvc := zones.New(st, checker, logs.Module("zones"))
	userSvc.UseStructure(zoneSvc)
	// Accounts without assignment (ROLE-017) exist only in the rights
	// model 1.4.
	accountsJob := accounts.New(st, userSvc, mailSvc, logs.Module("users"))
	if opts.Hooks != nil {
		opts.Hooks.RunAccounts = accountsJob.Run
	}
	if err := users.EnsureModelV2Defaults(ctx, st); err != nil {
		return err
	}
	serverSvc := servers.NewService(st, checker, box, logs.Module("servers"))
	if err := serverSvc.CheckCredentials(ctx); err != nil {
		return err
	}
	// RCON connections before serving (Architecture 5.4); they keep
	// reconnecting in the background.
	var runtime *cache.Cache
	var hub *eventbus.Hub
	var messages *feed.Feed
	// The connections start before the views exist.
	var statusViews atomic.Pointer[agentview.View]
	conns := connmgr.New(rcon.Registry{"source-rcon": source.Adapter{}, httpapi.Protocol: httpapi.Adapter{}, webrcon.Protocol: webrcon.Adapter{}, battleye.Protocol: battleye.Adapter{}, telnet.Protocol: telnet.Adapter{}}, serverSvc, logs.Module("rcon"), connmgr.Options{
		ProbeInterval: cfg.RCON.Probe, IdleProbe: cfg.RCON.IdleProbe, ProbeTimeout: cfg.RCON.ProbeTimeout,
		MaxBackoff: cfg.RCON.MaxBackoff, DialTimeout: cfg.RCON.DialTimeout, QueueSize: cfg.RCON.Queue,
		// The end of validity of a pinned certificate is filled in at
		// the first connection with the pin (D-073).
		OnCertificate: serverSvc.CertificateSeen,
		OnStatus: func(id string, s connmgr.Status) {
			if s != connmgr.Connected && runtime != nil {
				runtime.Invalidate(id, "rcon_"+string(s))
			}
			if hub != nil {
				hub.PublishStatus(id, s, time.Now())
			}
			if v := statusViews.Load(); v != nil {
				v.StatusChanged(id)
			}
		},
		// What a game server sends unasked goes to whoever watches (PROT-004).
		OnMessage: func(id, text string) { messages.Message(id, text) },
	})
	runtime = cache.New(st, conns, logs.Module("cache"))
	runtime.SetRefresh(cfg.PlayersRefresh)
	hub = eventbus.NewHub(checker, runtime, authSvc, logs.Module("ws"), eventbus.SettingsLimits(st, logs.Module("ws")))
	authSvc.OnSessionsEnded(hub.CloseSessions)
	messages = feed.New(ctx, masking, hub)
	serverSvc.SetConnections(conns)
	if err := conns.Start(ctx); err != nil {
		return err
	}
	defer conns.Wait()
	if err := commands.EnsureDefaults(ctx, st); err != nil {
		return err
	}
	cmdSvc := commands.NewService(st, checker, conns, logs.Module("cmd"))
	cmdSvc.SetTimeout(cfg.CommandTimeout)
	cmdSvc.Publish = hub.PublishConsole

	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Go(func() { backup.Schedule(ctx, st, backups) })
	wg.Go(func() { cleanup.Schedule(ctx, st, logs.Module("audit")) })
	wg.Go(func() { accountsJob.Schedule(ctx) })
	// A changed profile can change a connection (end marker, dialect): the
	// servers concerned reconnect at once, not at the next break (PROT-001).
	importer.OnImported(func() {
		masking.ProfilesChanged()
		if err := conns.Refresh(ctx); err != nil {
			logs.Module("rcon").Error("connections not refreshed", slog.Any("err", err))
		}
	})
	wg.Go(func() { importer.Watch(ctx) })

	// Agent port with the panel's own key pair (Design 1.1, NFR-001).
	panelKey, err := keys.LoadOrCreateIdentity(logs.Module("keys"), filepath.Join(cfg.SecretsDir, keys.PanelKeyFile))
	if err != nil {
		return err
	}
	agentSvc := agentadmin.NewService(st, logs.Module("agent"), cfg.AgentPublicAddr)
	agentSvc.SetImageRepo(cfg.ImageRepo)
	agents := agenthub.New(panelKey, logs.Module("agent"), agenthub.Options{
		Registry: agentSvc, MaxConnections: cfg.AgentPort.MaxConnections, MaxClientConnections: cfg.AgentPort.MaxClientConnections,
		Throttle: agenthub.ThrottleOptions{PerMinute: cfg.AgentPort.ConnectsPerMinute, Burst: cfg.AgentPort.ConnectBurst},
	})
	agentData := cache.NewAgentData(logs.Module("cache"))
	agents.OnMessage(agentData.Receive)
	agents.OnDisconnect(agentData.Disconnected)
	serverSvc.SetActions(agents, conns)
	views := agentview.New(st, agentData, agents, hub, logs.Module("agent"))
	views.UseMasking(ctx, masking)
	serverSvc.UseMasking(masking)
	views.UseReachability(conns.Status)
	views.SetPlayers(runtime)
	statusViews.Store(views)
	hub.SetAgentViews(views)
	views.WatchDisplay(ctx, hub)
	checker.OnInvalidate(views.DisplayChanged)
	diagSvc := diag.NewService(st, logs.Module("diag"))
	diagSvc.Use(agents, masking.Always())
	serverSvc.OnChange(func(string) {
		masking.ProfilesChanged()
		views.Wake()
	})
	wg.Go(func() { views.Run(ctx) })
	agentSvc.SetHub(agents)
	wg.Go(func() { agentSvc.ClosePairing(ctx, time.Minute) })
	agentAddr := make(chan net.Addr, 1)
	agentErr := make(chan error, 1)
	wg.Go(func() { agentErr <- agents.Serve(ctx, cfg.AgentAddr, func(a net.Addr) { agentAddr <- a }) })
	var boundAgent net.Addr
	select {
	case boundAgent = <-agentAddr:
	case err := <-agentErr:
		return fmt.Errorf("agent port %s: %w", cfg.AgentAddr, err)
	}
	if opts.AgentReady != nil {
		opts.AgentReady(boundAgent)
	}

	webLog := logs.Module("web")
	proxies := web.Proxies{Trusted: cfg.TrustedProxies, PublicURL: cfg.PublicURL}
	if !proxies.HTTPSKnown() {
		webLog.Warn("RCD_PUBLIC_URL is not https: session cookies are only marked Secure " +
			"when a trusted proxy (RCD_TRUSTED_PROXIES) sends X-Forwarded-Proto: https")
	}
	handler := web.NewHandler(web.Options{Features: features.Default(), Log: webLog, UI: opts.UI, Proxies: proxies, Store: st, Servers: serverSvc, Commands: cmdSvc, Cache: runtime, Hub: hub, Auth: authSvc, Perm: checker, Users: userSvc, Mail: mailSvc, Masking: maskSettings,
		Invites: users.NewInvites(userSvc, hasher), Profiles: users.NewProfiles(userSvc, hasher, authSvc.RevokeOtherSessions),
		Agents: agentSvc, Runtime: views, Diag: diagSvc, Zones: zoneSvc, Backups: backups,
	})
	return web.Serve(ctx, cfg.HTTPAddr, netlimit.Options{Max: cfg.MaxConnections, PerClient: cfg.MaxClientConnections, MaxAge: cfg.MaxAnonymousAge, Exempt: proxies.Trust}, handler, webLog,
		func(addr net.Addr) {
			logs.Root().Info("ready", logging.Event(logging.AppReady),
				slog.String(logging.KeyVersion, buildinfo.Version), slog.String("http_addr", addr.String()),
				slog.String("agent_addr", boundAgent.String()), slog.String("panel_fingerprint", panelKey.Fingerprint()))
			if opts.Ready != nil {
				opts.Ready(addr)
			}
		})
}
