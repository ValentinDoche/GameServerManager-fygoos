//go:build linux

// Command fake stands in for gameservermanager in the tests of the package
// scripts: same commands and options, no Docker. A compiled program and not a
// script, because the scripts recognize a process by its /proc/<pid>/exe.
//
// Next to bin/, the folder fake/ drives it (its environment is empty): it adds
// a line to fake/calls for each run, and fake/mode makes it misbehave.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

var version = "fake"

func main() {
	if len(os.Args) < 2 {
		log.Fatal("no command")
	}
	verb, args := os.Args[1], os.Args[2:]
	flags := flag.NewFlagSet(verb, flag.ExitOnError)
	text := func(names ...string) {
		for _, n := range names {
			flags.String(n, "", "")
		}
	}
	switch verb {
	case "broker":
		text("socket", "docker", "servers", "state")
		for _, n := range []string{"web-uid", "web-gid", "game-uid", "game-gid"} {
			flags.Int(n, -1, "")
		}
	case "serve":
		text("socket", "broker", "state", "prefix")
	case "cleanup":
		text("docker")
		flags.Duration("timeout", time.Minute, "")
	case "version":
		fmt.Println(version)
		return
	case "docker": // a Docker without containers: docker <socket> [left]
		docker(args)
		return
	case "sleep": // a container of the tests
		time.Sleep(5 * time.Minute)
		return
	default:
		log.Fatalf("unknown command %q", verb)
	}
	flags.Parse(args)
	get := func(name string) string { return flags.Lookup(name).Value.String() }
	flags.VisitAll(func(f *flag.Flag) {
		if v := f.Value.String(); v == "" || v == "-1" {
			log.Fatalf("%s: -%s is missing", verb, f.Name)
		}
	})

	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	control := filepath.Join(filepath.Dir(filepath.Dir(exe)), "fake")
	record(control, verb, args)
	raw, _ := os.ReadFile(filepath.Join(control, "mode"))
	mode := strings.TrimSpace(string(raw))

	if verb == "cleanup" {
		if mode == "cleanup-error" {
			log.Fatal("cleanup: asked to fail") // status 1
		}
		return
	}
	if verb == "serve" && os.Getuid() == 0 {
		log.Fatal("serve: refuses to run as root")
	}
	if mode == verb+"-exits" {
		log.Fatal("asked to end")
	}
	stop := make(chan os.Signal, 1)
	if mode == verb+"-ignores-term" {
		signal.Ignore(syscall.SIGTERM)
	} else {
		signal.Notify(stop, syscall.SIGTERM)
	}
	if mode != verb+"-no-socket" {
		listen(verb, mode, get)
	}
	<-stop
}

// docker answers what the cleanup asks. With "left", it has one container of
// the app and refuses to remove it.
func docker(args []string) {
	if len(args) == 0 {
		log.Fatal("docker: no socket")
	}
	list := "[]"
	if len(args) > 1 {
		list = `[{"Id":"` + strings.Repeat("a", 64) + `","State":"exited","Labels":{"gsm.managed":"true"}}]`
	}
	listener, err := net.Listen("unix", args[0])
	if err != nil {
		log.Fatal(err)
	}
	log.Fatal(http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_ping":
			fmt.Fprint(w, "OK")
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/containers/json"):
			fmt.Fprint(w, list)
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/networks"):
			fmt.Fprint(w, "[]")
		default:
			http.Error(w, `{"message":"refused by the test"}`, http.StatusInternalServerError)
		}
	})))
}

// listen opens the socket, once the program has shown that it can write in its
// folder and, for the web server, reach the broker.
func listen(verb, mode string, get func(string) string) {
	must := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(get("state"), "state.json"), []byte("{}\n"), 0600))
	if verb == "serve" {
		c, err := net.Dial("unix", get("broker"))
		must(err)
		c.Close()
	}
	listener, err := net.Listen("unix", get("socket"))
	must(err)
	if mode == verb+"-slow-rights" {
		time.Sleep(time.Second)
	}
	if verb == "serve" {
		must(os.Chmod(get("socket"), 0666))
	} else {
		must(os.Chmod(get("socket"), 0600))
		if os.Getuid() == 0 {
			var uid, gid int
			fmt.Sscan(get("web-uid"), &uid)
			fmt.Sscan(get("web-gid"), &gid)
			must(os.Chown(get("socket"), uid, gid))
		}
	}
	go http.Serve(listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "fake")
	}))
}

// record adds one line to fake/calls, if the test made this file.
func record(control, verb string, args []string) {
	f, err := os.OpenFile(filepath.Join(control, "calls"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return
	}
	defer f.Close()
	groups, _ := os.Getgroups()
	caps := ""
	status, _ := os.ReadFile("/proc/self/status")
	for _, line := range strings.Split(string(status), "\n") {
		if v, ok := strings.CutPrefix(line, "CapBnd:\t"); ok {
			caps = v
		}
	}
	var names []string
	for _, v := range os.Environ() {
		names = append(names, strings.SplitN(v, "=", 2)[0])
	}
	fmt.Fprintf(f, "%s uid=%d gid=%d groups=%v capbnd=%s env=%s args=%s\n", verb,
		os.Getuid(), os.Getgid(), groups, caps, strings.Join(names, ","), strings.Join(args, " "))
}
