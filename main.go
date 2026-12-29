package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"strings"

	"os"
	"os/signal"
	"runtime"
	"runtime/debug"

	"sync"
	"syscall"
	"tailscalekeen/internal/cloudportal"
	"time"
)

// limitListener не даёт открыть больше N одновременных соединений (как в Python-версии: 32).
type limitListener struct {
	net.Listener
	sem chan struct{}
}

type limitConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}

func (l *limitListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.sem <- struct{}{}:
			return &limitConn{Conn: c, release: func() { <-l.sem }}, nil
		default:
			c.Close()
		}
	}
}

func main() {
	// Экономия памяти на роутере: два потока, агрессивный сборщик мусора, мягкий предел.
	runtime.GOMAXPROCS(2)
	debug.SetGCPercent(40)
	debug.SetMemoryLimit(32 << 20)
	os.Setenv("PATH", "/opt/bin:/opt/sbin:/usr/sbin:/usr/bin:/sbin:/bin")
	// Entware installs its CA bundle under /opt, outside Go's default Linux paths.
	if os.Getenv("SSL_CERT_FILE") == "" {
		for _, path := range []string{"/opt/etc/ssl/certs/ca-certificates.crt", "/opt/etc/ssl/cert.pem"} {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				_ = os.Setenv("SSL_CERT_FILE", path)
				break
			}
		}
	}
	_ = syscall.Umask(0o077)
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "cloud-login-event":
			recordCloudLogin()
			return
		case "cloud-portal":
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
			defer stop()
			if err := cloudportal.Run(ctx); err != nil {
				log.Fatal("portal unavailable")
			}
			return
		}
	}

	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		handled, err := lifecycleCLI(os.Args[1:])
		if !handled && err == nil {
			err = manageCLI(os.Args[1:])
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	state := flag.String("state", "/opt/etc/tailscale-panel", "каталог настроек панели")
	showVersion := flag.Bool("version", false, "показать версию")
	flag.Parse()
	if *showVersion {
		fmt.Println(Version)
		return
	}

	svc := NewService(*state)
	app, err := NewApp(*state, svc)
	if err != nil {
		log.Fatalf("не удалось запустить панель: %v", err)
	}

	bind := gs(svc.config, "bind")
	if bind == "" {
		bind = "0.0.0.0"
	}
	port := 8092
	if f, ok := svc.config["port"].(float64); ok && f >= 1 && f <= 65535 {
		port = int(f)
	}
	app.ports = &Ports{app: app, bind: bind, timeout: 120 * time.Second}
	svc.reboot = newRouterReboot(svc, app.ports)
	if err := app.ports.start(port); err != nil {
		log.Fatalf("не удалось открыть порт %d: %v", port, err)
	}
	// An interrupted process may still have an active worker. Never rewrite
	// that worker's receipt while it holds the shared operation lock.
	svc.jobs.recoverPending()
	exitCtx, stopExit := context.WithCancel(context.Background())
	publicDone := make(chan struct{})
	go func() { defer close(publicDone); svc.watchPublic(exitCtx) }()
	go svc.watchLists(exitCtx)
	pathsDone := make(chan struct{})
	go func() { defer close(pathsDone); svc.watchPathChoices(exitCtx) }()
	autoDone := make(chan struct{})
	go func() { defer close(autoDone); svc.watchAutomation(exitCtx) }()
	lanDone := make(chan struct{})
	go func() { defer close(lanDone); svc.watchLANServices(exitCtx) }()
	domainsDone, catalogDone := make(chan struct{}), make(chan struct{})
	go func() { defer close(domainsDone); svc.watchServiceDomains(exitCtx) }()
	go func() { defer close(catalogDone); svc.watchServiceCatalog(exitCtx) }()
	sharesDone := make(chan struct{})
	go func() { defer close(sharesDone); svc.watchShares(exitCtx) }()
	go svc.watchListDNS(exitCtx)
	go svc.watchToolProbes(exitCtx)
	go svc.watchFleetTrials(exitCtx)
	go svc.watchFleet(exitCtx)
	go svc.watchMonitor(exitCtx)
	go svc.watchRouteSync(exitCtx)
	go svc.watchBackupSchedule(exitCtx)
	go svc.watchFleetHub(exitCtx)
	cloudDone := make(chan struct{})
	go func() { defer close(cloudDone); svc.cloudSyncLoop(exitCtx) }()
	go app.watchAdminMaintenance(exitCtx)
	usbPlansDone := make(chan struct{})
	go func() { defer close(usbPlansDone); app.watchUSBPlans(exitCtx) }()
	exitDone := make(chan struct{})
	go func() { defer close(exitDone); svc.watchExit(exitCtx) }()
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if svc.state == panelState {
			if err := syncStartupLAN(svc.state, lanHook); err != nil {
				log.Print("Startup LAN sync failed; check the network hook audit and LAN settings")
			}
		}
		svc.maintain(stop)
	}()
	log.Printf("TailscaleKeen %s слушает %s:%d", Version, bind, port)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, os.Interrupt)
	<-sig
	app.stopping.Store(true)
	stopExit()
	svc.flushMonitorArchive()
	close(stop)
	app.ports.close()
	svc.jobs.waitIdle()
	<-finished
	<-exitDone
	<-pathsDone
	<-autoDone
	<-publicDone
	<-lanDone
	<-domainsDone
	<-catalogDone
	<-sharesDone
	<-usbPlansDone
	<-cloudDone
}
