// Command gameservermanager serves Game Server Manager for FygoOS: the FygoOS
// window (Unix socket) and the port from the package settings, both through
// gateway-fygoos. PROTOTYPE: one game, thrown away if the architecture changes.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"

	gateway "github.com/ValentinDoche/gateway-fygoos"

	"gameservermanager-fygoos/gsm"
)

func main() {
	socket := flag.String("socket", "app.sock", "Unix socket for the FygoOS gateway")
	prefix := flag.String("prefix", "/app/gameservermanager", "gateway path prefix")
	settings := flag.String("settings", "settings", "port settings (port_access=, port=)")
	data := flag.String("data", "data", "folder for servers.json and the servers")
	docker := flag.String("docker", "/var/run/docker.sock", "Unix socket of the Docker Engine")
	gameUID := flag.Int("game-uid", 64200, "UID and GID of the game servers when this program runs as root")
	socketUIDs := flag.String("socket-uids", "", "UIDs allowed to make changes through the socket, besides root (e.g. 123,456)")
	dev := flag.Bool("dev", false, "local trials: allow changes through the port on 127.0.0.1 (refused as root)")
	flag.Parse()

	uids, err := gsm.ParseUIDs(*socketUIDs)
	if err != nil {
		log.Fatalf("-socket-uids: %v", err)
	}
	access := gsm.NewAccess(gateway.PeerUID, uids)
	if *dev {
		if err := access.AllowDev(os.Geteuid()); err != nil {
			log.Fatalf("-dev: %v", err)
		}
		log.Print("-dev: changes are allowed through the port on 127.0.0.1")
	}

	m, err := gsm.New(gsm.Options{DataDir: *data, Engine: gsm.NewDocker(*docker), GameUID: *gameUID})
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	go m.Run(ctx)
	err = gateway.Serve(ctx, gsm.Handler(m, *prefix, access), *socket, *settings)
	stop()
	m.Close() // the game servers keep running
	if err != nil {
		log.Fatal(err)
	}
}
