package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// contract checks every API request the tests send, and every response the
// server gives, against api/openapi.yaml. An undocumented status code, a
// missing required field or a field of the wrong type fails the test, so
// the spec cannot drift from the implementation.
type contract struct {
	doc    *openapi3.T
	router routers.Router
	mu     sync.Mutex
	seen   map[string]bool // operationId -> exercised
}

var registerDecoders sync.Once

func loadContract(t *testing.T, base string) *contract {
	t.Helper()
	registerDecoders.Do(func() {
		for _, ct := range []string{"application/pdf", "image/jpeg", "image/png", "image/tiff"} {
			openapi3filter.RegisterBodyDecoder(ct, openapi3filter.FileBodyDecoder)
		}
	})
	loader := openapi3.NewLoader()
	doc, err := loader.LoadFromFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		t.Fatalf("spec is not valid: %v", err)
	}
	doc.Servers = openapi3.Servers{{URL: base + "/api/v1"}}
	router, err := gorillamux.NewRouter(doc)
	if err != nil {
		t.Fatal(err)
	}
	return &contract{doc: doc, router: router, seen: map[string]bool{}}
}

// check validates one exchange. Requests the test sends malformed on
// purpose are passed with checkRequest=false; their responses are still
// checked.
func (c *contract) check(t *testing.T, req *http.Request, reqBody []byte, res *http.Response, resBody []byte, checkRequest bool) {
	t.Helper()
	ctx := context.Background()
	vreq := req.Clone(ctx)
	vreq.Body = io.NopCloser(bytes.NewReader(reqBody))
	route, params, err := c.router.FindRoute(vreq)
	if err != nil {
		t.Errorf("contract: %s %s is not in the spec: %v", req.Method, req.URL.Path, err)
		return
	}
	c.mu.Lock()
	c.seen[route.Operation.OperationID] = true
	c.mu.Unlock()
	in := &openapi3filter.RequestValidationInput{
		Request: vreq, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, MultiError: true},
	}
	if checkRequest {
		if err := openapi3filter.ValidateRequest(ctx, in); err != nil {
			t.Errorf("contract: request %s %s does not match the spec: %v", req.Method, req.URL.Path, err)
		}
	}
	out := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: in, Status: res.StatusCode, Header: res.Header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true, MultiError: true},
	}
	out.SetBodyBytes(resBody)
	if err := openapi3filter.ValidateResponse(ctx, out); err != nil {
		t.Errorf("contract: response %d to %s %s does not match the spec: %v\nbody: %.400s",
			res.StatusCode, req.Method, req.URL.Path, err, resBody)
	}
}

// client sends API calls and checks them against the contract.
type client struct {
	t    *testing.T
	base string
	c    *contract
}

func newClient(t *testing.T, srv *httptest.Server) *client {
	return &client{t: t, base: srv.URL, c: loadContract(t, srv.URL)}
}

type call struct {
	method, path, token string
	body                any // []byte is sent as application/octet-stream
	header              map[string]string
	malformed           bool // skip request validation
	offSpec             bool // a path the spec does not have (404 tests)
}

// do performs the call; path is relative to /api/v1 unless it starts with
// "/internal", "/healthz" or "/.well-known".
func (cl *client) do(x call) (*http.Response, []byte) {
	cl.t.Helper()
	var body []byte
	ct := ""
	switch b := x.body.(type) {
	case nil:
	case []byte:
		body, ct = b, "application/octet-stream"
	case string:
		body, ct = []byte(b), "application/json"
	default:
		var err error
		if body, err = json.Marshal(b); err != nil {
			cl.t.Fatal(err)
		}
		ct = "application/json"
	}
	api := !strings.HasPrefix(x.path, "/internal") && !strings.HasPrefix(x.path, "/healthz") &&
		!strings.HasPrefix(x.path, "/.well-known")
	u := cl.base + x.path
	if api {
		u = cl.base + "/api/v1" + x.path
	}
	req, err := http.NewRequest(x.method, u, bytes.NewReader(body))
	if err != nil {
		cl.t.Fatal(err)
	}
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if x.token != "" {
		req.Header.Set("Authorization", "Bearer "+x.token)
	}
	for k, v := range x.header {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		cl.t.Fatal(err)
	}
	defer res.Body.Close()
	resBody, err := io.ReadAll(res.Body)
	if err != nil {
		cl.t.Fatal(err)
	}
	if api && !x.offSpec {
		cl.c.check(cl.t, req, body, res, resBody, !x.malformed)
	}
	return res, resBody
}

// json performs the call, requires status want and decodes into out.
func (cl *client) json(x call, want int, out any) *http.Response {
	cl.t.Helper()
	res, b := cl.do(x)
	if res.StatusCode != want {
		cl.t.Fatalf("%s %s = %d, want %d: %s", x.method, x.path, res.StatusCode, want, b)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			cl.t.Fatalf("%s %s: decode: %v", x.method, x.path, err)
		}
	}
	return res
}

// problem performs the call and requires a problem document with code.
func (cl *client) problem(x call, status int, code string) *http.Response {
	cl.t.Helper()
	res, b := cl.do(x)
	var p struct {
		Status    int    `json:"status"`
		Code      string `json:"code"`
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(b, &p)
	if res.StatusCode != status || p.Code != code || p.Status != status {
		cl.t.Fatalf("%s %s = %d %q, want %d %q: %s", x.method, x.path, res.StatusCode, p.Code, status, code, b)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
		cl.t.Fatalf("problem Content-Type = %q", ct)
	}
	if p.RequestID == "" || p.RequestID != res.Header.Get("X-Request-ID") {
		cl.t.Fatalf("problem must carry the request id: %q vs %q", p.RequestID, res.Header.Get("X-Request-ID"))
	}
	return res
}
