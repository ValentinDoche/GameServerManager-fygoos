// Package gsm is the web server: the UI, the API, who may do what, names and
// consoles. It runs without rights and never sees Docker: the broker acts for it.
package gsm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"gameservermanager-fygoos/gsm/wire"
)

// Broker is what this side knows of the broker: its verbs. See BROKER.md.
type Broker interface {
	Runtime(ctx context.Context) (wire.Runtime, error)
	Games(ctx context.Context) ([]wire.Game, error)
	Servers(ctx context.Context) ([]wire.Server, error)
	Install(ctx context.Context, id string, q wire.Install) error
	// Do runs a verb without parameters: start, stop, kill, remove, delete-files.
	Do(ctx context.Context, id, verb string) error
	Input(ctx context.Context, id, line string) error
	// Logs follows the last container of a server until it stops. each gets its
	// id, and ends the log by returning false.
	Logs(ctx context.Context, id string, since time.Time, each func(container string, c wire.Chunk) bool) error
}

const (
	quickCall = 40 * time.Second // more than the broker waits for Docker
	longCall  = 35 * time.Minute // a start may have to download the image
	maxAnswer = 4 << 20
)

// Client talks to the broker on its Unix socket.
type Client struct{ http *http.Client }

func NewClient(socket string) *Client {
	return newClient(func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	})
}

func newClient(dial func(context.Context) (net.Conn, error)) *Client {
	return &Client{&http.Client{Transport: &http.Transport{
		DialContext:     func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
		MaxIdleConns:    4,
		IdleConnTimeout: 30 * time.Second,
	}}}
}

func (c *Client) open(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	u := url.URL{Scheme: "http", Host: "broker", Path: "/v1/" + path, RawQuery: query.Encode()}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, wire.Fail(CodeNoBroker, err)
	}
	if resp.StatusCode >= 300 {
		defer resp.Body.Close()
		var e struct{ Code wire.Code }
		json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&e) //nolint:errcheck // then the code is unknown
		if _, known := messages[e.Code]; !known {
			return nil, wire.Failf(wire.CodeInternal, "broker: %s", resp.Status)
		}
		return nil, wire.Fail(e.Code, errors.New("said the broker"))
	}
	return resp, nil
}

func (c *Client) call(ctx context.Context, limit time.Duration, method, path string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	resp, err := c.open(ctx, method, path, nil, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(out); err != nil {
		return wire.Fail(CodeNoBroker, err)
	}
	return nil
}

func (c *Client) Runtime(ctx context.Context) (r wire.Runtime, err error) {
	return r, c.call(ctx, quickCall, "GET", "runtime", nil, &r)
}

func (c *Client) Games(ctx context.Context) (list []wire.Game, err error) {
	if err := c.call(ctx, quickCall, "GET", "templates", nil, &list); err != nil {
		return nil, err
	}
	for i := range list {
		if err := list[i].Compile(); err != nil {
			return nil, wire.Fail(wire.CodeInternal, err)
		}
	}
	return list, nil
}

func (c *Client) Servers(ctx context.Context) (list []wire.Server, err error) {
	return list, c.call(ctx, quickCall, "GET", "servers", nil, &list)
}

func (c *Client) Install(ctx context.Context, id string, q wire.Install) error {
	if !wire.ValidID(id) {
		return wire.Fail(wire.CodeBadRequest, nil)
	}
	return c.call(ctx, quickCall, "PUT", "servers/"+id, q, nil)
}

func (c *Client) Do(ctx context.Context, id, verb string) error {
	if !wire.ValidID(id) {
		return wire.Fail(wire.CodeNotFound, nil)
	}
	return c.call(ctx, longCall, "POST", "servers/"+id+"/"+verb, nil, nil)
}

func (c *Client) Input(ctx context.Context, id, line string) error {
	if !wire.ValidID(id) {
		return wire.Fail(wire.CodeNotFound, nil)
	}
	return c.call(ctx, quickCall, "POST", "servers/"+id+"/input", wire.Input{Line: line}, nil)
}

func (c *Client) Logs(ctx context.Context, id string, since time.Time, each func(string, wire.Chunk) bool) error {
	if !wire.ValidID(id) {
		return wire.Fail(wire.CodeNotFound, nil)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	query := url.Values{}
	if !since.IsZero() {
		query.Set("since", since.UTC().Format(time.RFC3339Nano))
	}
	resp, err := c.open(ctx, "GET", "servers/"+id+"/logs", query, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	container, dec := resp.Header.Get(wire.HeaderContainer), json.NewDecoder(resp.Body)
	for {
		var ch wire.Chunk
		if err := dec.Decode(&ch); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		if !each(container, ch) {
			return nil
		}
	}
}
