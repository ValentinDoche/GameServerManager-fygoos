// Command gameservermanager is Game Server Manager for FygoOS, in two processes:
// a small broker that runs as root and holds the Docker socket, and the web
// server of the FygoOS window, which has no rights. See gsm/BROKER.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	gateway "github.com/ValentinDoche/gateway-fygoos"

	"gameservermanager-fygoos/gsm"
	"gameservermanager-fygoos/gsm/broker"
	"gameservermanager-fygoos/gsm/logs"
)

var version = "dev" // set by the build: -ldflags "-X main.version=1.0.0-1"

const usage = `usage: gameservermanager broker|serve|cleanup|version [flags]
  broker   holds the Docker socket and runs the game servers (root)
  serve    serves the FygoOS window (an ordinary user)
  cleanup  stops and removes every container and network of the app (root)`

const dockerSocket = "/var/run/docker.sock"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	run, known := map[string]func(context.Context, []string) error{
		"broker": runBroker, "serve": runServe, "cleanup": runCleanup,
		"version": func(context.Context, []string) error { _, err := fmt.Println(version); return err },
	}[os.Args[1]]
	if !known {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(ctx, os.Args[2:]); err != nil {
		log.Printf("%s: %v", os.Args[1], err)
		var e *exit
		if errors.As(err, &e) {
			os.Exit(e.code)
		}
		os.Exit(1)
	}
}

// exit is an error with an exit code of its own.
type exit struct {
	code int
	error
}

func parse(f *flag.FlagSet, args []string) error {
	f.Parse(args) //nolint:errcheck // it exits
	if f.NArg() > 0 {
		return fmt.Errorf("unexpected %q", f.Arg(0))
	}
	return nil
}

func runBroker(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("broker", flag.ExitOnError)
	socket := f.String("socket", "", "Unix socket to make, for the web server only")
	docker := f.String("docker", dockerSocket, "Unix socket of the Docker Engine")
	servers := f.String("servers", "", "folder of the servers")
	state := f.String("state", "", "private folder of the registry")
	webUID := f.Int("web-uid", 0, "UID of the web server")
	webGID := f.Int("web-gid", 0, "GID of the web server")
	gameUID := f.Int("game-uid", 0, "first of the UIDs of the game servers, one for each")
	gameGID := f.Int("game-gid", 0, "first of the GIDs of the game servers, one for each")
	if err := parse(f, args); err != nil {
		return err
	}
	if *socket == "" || *servers == "" || *state == "" {
		return errors.New("-socket, -servers and -state are required")
	}
	uids, gids := []int{*webUID, *gameUID}, []int{*webGID, *gameGID}
	for _, id := range append(uids, gids...) {
		if id <= 0 {
			return errors.New("-web-uid, -web-gid, -game-uid and -game-gid are required, and not 0")
		}
	}
	if in(*webUID, *gameUID) || in(*webGID, *gameGID) {
		return fmt.Errorf("the web server and the games need different users and groups: the games take %d, from -game-uid and -game-gid", broker.MaxServers)
	}
	if os.Geteuid() != 0 {
		return errors.New("must run as root")
	}
	for _, path := range []string{*socket, *servers, *state} {
		if err := broker.Trusted(path); err != nil {
			return err
		}
	}
	log.SetOutput(logs.Limited(os.Stderr, logs.MaxSize))
	b, err := broker.New(broker.Options{Servers: *servers, State: *state, GameUID: *gameUID, GameGID: *gameGID, Engine: broker.NewDocker(*docker)})
	if err != nil {
		return err
	}
	l, err := broker.Listen(*socket, *webUID, *webGID)
	if err != nil {
		return err
	}
	log.Printf("broker %s: listening on %s", version, *socket)
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watched := make(chan struct{})
	go func() { b.Run(ctx); close(watched) }()
	err = b.Serve(ctx, l)
	stop()
	<-watched
	b.Close() // the game servers keep running
	return err
}

// in says if an id is one of those of the games.
func in(id, first int) bool { return id >= first && id < first+broker.MaxServers }

func runServe(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("serve", flag.ExitOnError)
	socket := f.String("socket", "", "Unix socket for the FygoOS gateway")
	brokerSocket := f.String("broker", "", "Unix socket of the broker")
	state := f.String("state", "", "private folder of the web server")
	prefix := f.String("prefix", "/app/gameservermanager", "gateway path prefix")
	socketUIDs := f.String("socket-uids", "", "tests: UIDs allowed on the socket, besides root (e.g. 123,456)")
	dev := f.Bool("dev", false, "local trials: also serve 127.0.0.1, where everybody is an admin")
	settings := f.String("settings", "", "with -dev: file with the port (port=)")
	if err := parse(f, args); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		return errors.New("refused as root: this process must not have rights")
	}
	if *socket == "" || *brokerSocket == "" || *state == "" {
		return errors.New("-socket, -broker and -state are required")
	}
	if !*dev && *settings != "" {
		return errors.New("-settings needs -dev: there is no port in this version")
	}
	uids, err := gsm.ParseUIDs(*socketUIDs)
	if err != nil {
		return fmt.Errorf("-socket-uids: %w", err)
	}
	access := gsm.NewAccess(gateway.PeerUID, uids)
	if *dev {
		if gateway.ReadSettings(*settings).External {
			return errors.New("-dev: refused with port_access=true")
		}
		if err := access.AllowDev(os.Geteuid()); err != nil {
			return fmt.Errorf("-dev: %w", err)
		}
		log.Print("-dev: changes are allowed through the port on 127.0.0.1")
	} else {
		// The gateway reads this file for a port: one that can't exist gives none.
		*settings = filepath.Join(os.DevNull, "none")
	}
	log.SetOutput(logs.Limited(os.Stderr, logs.MaxSize))
	m, err := gsm.NewManager(gsm.NewClient(*brokerSocket), *state)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	watched := make(chan struct{})
	go func() { m.Run(ctx); close(watched) }()
	err = gateway.Serve(ctx, gsm.Handler(m, *prefix, access, gsm.NewAudit(*state)), *socket, *settings)
	stop()
	<-watched
	m.Close() // the game servers keep running
	return err
}

// runCleanup exits with 0 only when Docker says that nothing of ours is left: the
// removal of the app may delete the files after it. 1: something is left. 2: Docker
// does not answer, or the command is wrong: nobody knows.
func runCleanup(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("cleanup", flag.ExitOnError) // it exits with 2
	docker := f.String("docker", dockerSocket, "Unix socket of the Docker Engine")
	timeout := f.Duration("timeout", time.Minute, "time to let the servers stop")
	if err := parse(f, args); err != nil {
		return &exit{2, err}
	}
	games, err := broker.Templates()
	if err != nil {
		return &exit{2, err}
	}
	err = broker.Cleanup(ctx, broker.NewDocker(*docker), games, *timeout)
	if errors.Is(err, broker.ErrNoAnswer) {
		return &exit{2, err}
	}
	return err
}
