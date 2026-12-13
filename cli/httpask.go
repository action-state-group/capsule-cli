package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/action-state-group/agent-action-capsule/go/evidencerequest"
	"github.com/spf13/cobra"
)

// This file is the HTTP carriage of an evidence request: Evidence Request -04,
// "HTTP API" and "Carriage Rules" (agent-action-capsule
// spec/draft-mih-agent-evidence-request-04.md, commit 91c6df7f). It moves
// bytes and classifies what comes back; it signs and judges nothing. The reply
// is recorded with the existing `request --response`, and an absence with
// `request --absent-until`, so nothing here is a second recorder.

const (
	// wellKnownManifest is the registered well-known URI of the manifest
	// (RFC 8615; the draft's "Discovery: the Manifest").
	wellKnownManifest = "/.well-known/evidence-manifest"
	// maxHTTPReplyBytes bounds one reply or manifest read. A range answer is
	// capped by the responder's page size, so a larger body is not an answer.
	maxHTTPReplyBytes = 16 << 20
	httpAskTimeout    = 60 * time.Second
)

// Statuses of an HTTP exchange. Only answered carries a reply to record.
const (
	httpAnswered = "answered"
	// httpPending: nothing in the reply position arrived. It is never a
	// refusal, and the request stays pending until its deadline (draft,
	// "Asking": "Not a reply").
	httpPending = "pending"
	// httpInvalidReply: a reply in the reply position whose bytes fail the
	// reply rules. It was received, so it is never routed to an absence.
	httpInvalidReply = "invalid_reply"
)

type httpAskReport struct {
	Status        string   `json:"status"`
	RequestURL    string   `json:"request_url"`
	RequestDigest string   `json:"request_digest"`
	HTTPStatus    int      `json:"http_status,omitempty"`
	ContentType   string   `json:"content_type,omitempty"`
	Outcome       string   `json:"outcome,omitempty"`
	ReplyDigest   string   `json:"reply_digest,omitempty"`
	Output        string   `json:"output,omitempty"`
	Why           string   `json:"why,omitempty"`
	Location      string   `json:"location,omitempty"`
	Drafts        []string `json:"manifest_drafts,omitempty"`
	Profiles      []string `json:"manifest_profiles,omitempty"`
	Notes         []string `json:"notes,omitempty"`
}

// httpExchange is one response read, with no judgement yet.
type httpExchange struct {
	status      int
	contentType string
	location    string
	body        []byte
	err         error
}

// proxyHosts records the proxy addresses the transport was told to use, so the
// dial to a configured proxy is not held to the public-address guard (a
// proxy of your own network is the point of the proxy path) while a direct
// dial to a private address still is.
type proxyHosts struct {
	mu    sync.Mutex
	hosts map[string]bool
}

func (p *proxyHosts) add(u *url.URL) {
	host := u.Host
	if u.Port() == "" {
		port := "80"
		if u.Scheme == "https" {
			port = "443"
		}
		host = net.JoinHostPort(u.Hostname(), port)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hosts[host] = true
}

func (p *proxyHosts) has(address string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hosts[address]
}

// httpProxyFunc picks the proxy of a request: the environment's, as every Go
// client does (HTTPS_PROXY, HTTP_PROXY, NO_PROXY). A test replaces it, since
// the standard library reads the environment once per process.
var httpProxyFunc = http.ProxyFromEnvironment

// httpAskClient is the client of the HTTP ask. A test replaces it. Redirects
// are never followed: a redirect would carry the request to an address the
// asker never named, and a redirect is not a reply.
var httpAskClient = func() *http.Client {
	proxies := &proxyHosts{hosts: map[string]bool{}}
	guard := &net.Dialer{Timeout: 10 * time.Second, Control: publicOnly}
	plain := &net.Dialer{Timeout: 10 * time.Second}
	return &http.Client{
		Timeout: httpAskTimeout,
		Transport: &http.Transport{
			// Enterprise proxies are the stated need of this carriage.
			Proxy: func(r *http.Request) (*url.URL, error) {
				u, err := httpProxyFunc(r)
				if u != nil {
					proxies.add(u)
				}
				return u, err
			},
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if proxies.has(address) {
					return plain.DialContext(ctx, network, address)
				}
				return guard.DialContext(ctx, network, address)
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// do sends one request and reads at most maxHTTPReplyBytes of the body. A
// transport failure is returned in err and is not a reply.
func httpDo(ctx context.Context, client *http.Client, method, target, media string, body io.Reader, accept string) httpExchange {
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return httpExchange{err: err}
	}
	if media != "" {
		req.Header.Set("Content-Type", media)
	}
	req.Header.Set("Accept", accept)
	resp, err := client.Do(req)
	if err != nil {
		return httpExchange{err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPReplyBytes+1))
	if err != nil {
		return httpExchange{status: resp.StatusCode, err: err}
	}
	if len(data) > maxHTTPReplyBytes {
		return httpExchange{status: resp.StatusCode, err: fmt.Errorf("the response is larger than %d bytes", maxHTTPReplyBytes)}
	}
	loc := ""
	if l, e := resp.Location(); e == nil {
		loc = l.String()
	}
	return httpExchange{status: resp.StatusCode, contentType: resp.Header.Get("Content-Type"), location: loc, body: data}
}

// requireHTTPURL checks a URL the asker will contact: an absolute http(s) URL
// with no credentials. Plain http is for a network of your own and needs
// --allow-private-network, which also lifts the public-address guard.
func requireHTTPURL(raw, what string, allowPrivate bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return nil, InputError(what + " must be an absolute http(s) URL with no credentials or fragment")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowPrivate {
			return nil, InputError(what + " is plain http: the request would cross the network unprotected (--allow-private-network for a network of your own)")
		}
	default:
		return nil, InputError(what + " must be an https URL")
	}
	return u, nil
}

// classifyHTTPReply applies the carriage rules to one response in the reply
// position: Carriage Rules 5 and 6 and "Asking". Only a 200 whose
// Content-Type is exactly the request's media type, with bytes that are a
// reply, is a reply. Anything else leaves the request pending and is never a
// refusal: not a proxy's 403 or 407 page, not a 200 error object.
func classifyHTTPReply(ex httpExchange, media string) (status string, reply evidencerequest.Reply, why string) {
	switch {
	case ex.err != nil:
		return httpPending, reply, "no response: " + ex.err.Error()
	case ex.status != http.StatusOK:
		return httpPending, reply, fmt.Sprintf("HTTP %d is not a reply", ex.status)
	case ex.contentType != media:
		return httpPending, reply, fmt.Sprintf("the Content-Type %q is not the request's %q", ex.contentType, media)
	case len(ex.body) == 0:
		return httpPending, reply, "the body is empty"
	}
	msg := evidencerequest.Message{Octets: ex.body, MediaType: media}
	root, err := evidencerequest.Decode(msg)
	fields, isMap := root.(map[string]any)
	if err != nil || !isMap {
		return httpPending, reply, "the body is not a reply: it is not an encoded map"
	}
	_, envelope := fields["artifact_digest"]
	_, refusal := fields["reason"]
	if !envelope && !refusal {
		// An error object a proxy or a gateway wrote: a transport condition.
		return httpPending, reply, "the body is neither an envelope nor a refusal"
	}
	reply, err = evidencerequest.ParseReply(msg)
	if err != nil {
		return httpInvalidReply, reply, err.Error()
	}
	return httpAnswered, reply, ""
}

func replyOutcome(r evidencerequest.Reply) string {
	if r.Refusal != nil {
		return "refusal"
	}
	return "envelope"
}

// fillReply finishes a report from a classified exchange, writing the reply
// bytes to output when there are any.
func fillReply(rep *httpAskReport, ex httpExchange, media, output string) (reply evidencerequest.Reply, err error) {
	rep.HTTPStatus, rep.ContentType = ex.status, ex.contentType
	var status string
	status, reply, rep.Why = classifyHTTPReply(ex, media)
	rep.Status = status
	if status == httpPending {
		return reply, nil
	}
	rep.ReplyDigest = requestDigest(ex.body)
	if status == httpAnswered {
		rep.Outcome = replyOutcome(reply)
	}
	if output != "" {
		if err := os.WriteFile(output, ex.body, 0o600); err != nil {
			return reply, err
		}
		rep.Output = output
	}
	return reply, nil
}

// finishHTTP prints the report and maps its status to the exit: an answer is
// success, a missing reply is the partial class every carriage uses for
// "pending", and a received invalid reply is an input problem to look at.
func finishHTTP(c *cobra.Command, rep *httpAskReport) error {
	if err := Output(c, rep); err != nil {
		return err
	}
	switch rep.Status {
	case httpPending:
		return ErrPartial
	case httpInvalidReply:
		return Hint(ErrInput, "the responder sent a reply that fails the reply rules; it is saved and is not an absence: "+rep.Why)
	}
	return nil
}

func httpMediaFlag(c *cobra.Command) (string, error) {
	media, _ := c.Flags().GetString("media-type")
	if media != evidencerequest.MediaTypeJSON {
		return "", InputError("--media-type is application/json: the recorder `request --response` reads JSON, so a CBOR reply has no way to be recorded yet")
	}
	return media, nil
}

// manifestRequestURL reads the manifest at origin and returns its request_url
// and the version signals it states (draft, "Discovery: the Manifest").
func manifestRequestURL(ctx context.Context, client *http.Client, origin *url.URL, allowPrivate bool) (target string, drafts, profiles []string, err error) {
	u := *origin
	u.Path, u.RawQuery = wellKnownManifest, ""
	ex := httpDo(ctx, client, http.MethodGet, u.String(), "", nil, evidencerequest.MediaTypeJSON)
	if ex.err != nil {
		return "", nil, nil, Hint(ErrNoAnswer, "the manifest could not be read: "+ex.err.Error())
	}
	if ex.status != http.StatusOK {
		return "", nil, nil, Hint(ErrNoAnswer, fmt.Sprintf("the manifest request answered HTTP %d", ex.status))
	}
	var m struct {
		RequestURL string          `json:"request_url"`
		Drafts     json.RawMessage `json:"drafts"`
		Profiles   json.RawMessage `json:"profiles"`
		Bindings   json.RawMessage `json:"bindings"`
	}
	if err := json.Unmarshal(ex.body, &m); err != nil {
		return "", nil, nil, Hint(ErrNoAnswer, "the manifest is not a JSON object")
	}
	bindings := manifestTokens(m.Bindings)
	if !slices.Contains(bindings, "http") {
		return "", nil, nil, InputError("the manifest's bindings do not list http: this responder is not asked over HTTP here")
	}
	if m.RequestURL == "" {
		return "", nil, nil, InputError("the manifest lists http but names no request_url")
	}
	resolved, err := origin.Parse(m.RequestURL)
	if err != nil {
		return "", nil, nil, InputError("the manifest's request_url is not a URL")
	}
	if _, err := requireHTTPURL(resolved.String(), "the manifest's request_url", allowPrivate); err != nil {
		return "", nil, nil, err
	}
	return resolved.String(), manifestTokens(m.Drafts), manifestTokens(m.Profiles), nil
}

// manifestTokens reads a manifest member that is a text string or an array of
// text strings; anything else reads as absent.
func manifestTokens(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	return nil
}

func httpCommands() *cobra.Command {
	group := &cobra.Command{Use: "http", Short: "Carry evidence requests and answers over the HTTP API of Evidence Request -04"}
	group.AddCommand(httpAskCommand(), httpPollCommand())
	return group
}

func httpAskCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "ask", Short: "POST an evidence request to a responder's HTTP API; only a 200 reply is a reply, anything else leaves the request pending (a proxy's 403 or 407 page is never a refusal)", Args: NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		requestPath, _ := c.Flags().GetString("request")
		origin, _ := c.Flags().GetString("origin")
		direct, _ := c.Flags().GetString("request-url")
		output, _ := c.Flags().GetString("output")
		allow, _ := c.Flags().GetBool("allow-private-network")
		media, err := httpMediaFlag(c)
		if err != nil {
			return err
		}
		if requestPath == "" || (origin == "") == (direct == "") {
			return InputError("--request and exactly one of --origin (the responder's origin, whose manifest names the request URL) or --request-url are required")
		}
		octets, deadline, err := requestOf(requestPath, media)
		if err != nil {
			return err
		}
		return withPrivateNetwork(c, func() error {
			ctx, cancel := context.WithTimeout(c.Context(), 2*httpAskTimeout)
			defer cancel()
			client := httpAskClient()
			rep := &httpAskReport{RequestDigest: requestDigest(octets)}
			target := direct
			if origin != "" {
				o, err := requireHTTPURL(origin, "--origin", allow)
				if err != nil {
					return err
				}
				if target, rep.Drafts, rep.Profiles, err = manifestRequestURL(ctx, client, o, allow); err != nil {
					return err
				}
			}
			if _, err := requireHTTPURL(target, "the request URL", allow); err != nil {
				return err
			}
			rep.RequestURL = target
			if deadline.IsZero() {
				rep.Notes = append(rep.Notes, "the request has no deadline: the wait closes at your own timeout")
			}
			ex := httpDo(ctx, client, http.MethodPost, target, media, bytes.NewReader(octets), media)
			if ex.status == http.StatusAccepted && ex.err == nil {
				// A 202 is not a reply and records nothing (draft, "Pending
				// and Polling"). The status resource is read once after the
				// window closes, with `http poll`, before any absence.
				rep.Status, rep.HTTPStatus, rep.Why = httpPending, ex.status, "HTTP 202: the answer was deferred"
				// resp.Location resolves a relative Location against the request URL.
				rep.Location = ex.location
				if ex.location == "" {
					rep.Why = "HTTP 202 without a Location: the answer was deferred but cannot be fetched"
				} else {
					rep.Notes = append(rep.Notes, "after the deadline, read the status resource once with `http poll --location` before recording an absence")
				}
				return finishHTTP(c, rep)
			}
			if _, err := fillReply(rep, ex, media, output); err != nil {
				return err
			}
			if rep.Status == httpPending {
				rep.Notes = append(rep.Notes, "nothing arrived in the reply position: the request is still pending; record `request --absent-until` only once the window has closed")
			}
			return finishHTTP(c, rep)
		})
	}}
	f := cmd.Flags()
	f.String("request", "", "The request octets to send, as `request --output` wrote them")
	f.String("origin", "", "The responder's origin (https://host): its /.well-known/evidence-manifest names the request URL")
	f.String("request-url", "", "The request URL to POST to, skipping discovery")
	f.String("output", "", "Write the reply bytes here; record them with `request --response`")
	f.String("media-type", evidencerequest.MediaTypeJSON, "The request's media type; only application/json, which `request --response` reads")
	f.Bool("allow-private-network", false, "Reach loopback, private and link-local hosts, and plain http; a configured HTTP(S) proxy is always reachable")
	return cmd
}

func httpPollCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "poll", Short: "GET the status resource of a deferred (202) request once; a 200 reply under the ask's rules is the answer, anything else is not a reply", Args: NoArgs, RunE: func(c *cobra.Command, _ []string) error {
		location, _ := c.Flags().GetString("location")
		output, _ := c.Flags().GetString("output")
		requestPath, _ := c.Flags().GetString("request")
		allow, _ := c.Flags().GetBool("allow-private-network")
		media, err := httpMediaFlag(c)
		if err != nil {
			return err
		}
		if location == "" || requestPath == "" {
			return InputError("--location (the URL `http ask` printed) and --request (the request that was sent) are required")
		}
		octets, _, err := requestOf(requestPath, media)
		if err != nil {
			return err
		}
		if _, err := requireHTTPURL(location, "--location", allow); err != nil {
			return err
		}
		return withPrivateNetwork(c, func() error {
			ctx, cancel := context.WithTimeout(c.Context(), 2*httpAskTimeout)
			defer cancel()
			rep := &httpAskReport{RequestURL: location, RequestDigest: requestDigest(octets)}
			ex := httpDo(ctx, httpAskClient(), http.MethodGet, location, "", nil, media)
			if ex.status == http.StatusNoContent && ex.err == nil {
				rep.Status, rep.HTTPStatus, rep.Why = httpPending, ex.status, "HTTP 204: still pending after the final read"
				return finishHTTP(c, rep)
			}
			if _, err := fillReply(rep, ex, media, output); err != nil {
				return err
			}
			return finishHTTP(c, rep)
		})
	}}
	f := cmd.Flags()
	f.String("location", "", "The status resource URL `http ask` printed for a 202")
	f.String("request", "", "The request octets that were sent")
	f.String("output", "", "Write the reply bytes here; record them with `request --response`")
	f.String("media-type", evidencerequest.MediaTypeJSON, "The request's media type; only application/json")
	f.Bool("allow-private-network", false, "Reach loopback, private and link-local hosts, and plain http")
	return cmd
}
