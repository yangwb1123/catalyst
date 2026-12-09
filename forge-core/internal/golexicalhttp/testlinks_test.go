package golexicalhttp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const taskdHTTPTestPath = "examples/go-taskd/test/httpapi_test.go"

func parseTaskdTestFile(t *testing.T, path string, raw []byte) *parsedFile {
	t.Helper()
	source := SourceFile{Path: path, Content: raw}
	file, err := parseSource("examples/go-taskd", "example/taskd", source)
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func taskdTestFixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", taskdHTTPTestPath))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func knownTestRoutes() []Route {
	ctor := Symbol{PackagePath: "example/taskd/internal/httpapi", Name: "New", Kind: "function"}
	return []Route{
		{Constructor: ctor, Method: "POST", MuxPattern: "/tasks"},
		{Constructor: ctor, Method: "GET", MuxPattern: "/tasks"},
		{Constructor: ctor, Method: "GET", MuxPattern: "/tasks/"},
		{Constructor: ctor, Method: "PATCH", MuxPattern: "/tasks/"},
		{Constructor: ctor, Method: "DELETE", MuxPattern: "/tasks/"},
	}
}

func knownTestRegistrations() []routeRegistration {
	ctor := knownTestRoutes()[0].Constructor
	return []routeRegistration{
		{Constructor: ctor, MuxPattern: "/tasks"},
		{Constructor: ctor, MuxPattern: "/tasks/"},
	}
}

func selectedTestLinks(links []TestLink, method, testName string) []TestLink {
	var result []TestLink
	for _, link := range links {
		if link.Method == method && (testName == "" || link.Test.Name == testName) {
			result = append(result, link)
		}
	}
	return result
}

func TestTaskdPATCHTestReferencesUseRawSourceEvidence(t *testing.T) {
	raw := taskdTestFixture(t)
	file := parseTaskdTestFile(t, taskdHTTPTestPath, raw)
	got := selectedTestLinks(linkTests([]*parsedFile{file}, knownTestRoutes(), knownTestRegistrations()), "PATCH", "")
	names := []string{"TestPatchCompletes200AndPersists", "TestPatchMissing404"}
	shapes := []string{"symbolic_local_suffix", "literal_path"}
	literals := []string{"/tasks/", "/tasks/ghost"}
	if len(got) != len(names) {
		t.Fatalf("expected both lexical PATCH references, got %+v", got)
	}
	for i, link := range got {
		if link.Test != (Symbol{PackagePath: "example/taskd/test", Name: names[i], Kind: "test_function"}) {
			t.Errorf("unexpected test identity: %+v", link.Test)
		}
		if link.Constructor != knownTestRoutes()[0].Constructor || link.MuxPattern != "/tasks/" {
			t.Errorf("unexpected test target: %+v", link)
		}
		if link.RequestTargetShape != shapes[i] || link.RequestTargetLiteral != literals[i] {
			t.Errorf("lexical target = %q %q, want %q %q",
				link.RequestTargetShape, link.RequestTargetLiteral, shapes[i], literals[i])
		}
		checkTestEvidence(t, raw, link.Request, "do(t, http.MethodPatch, srv.URL+\"/tasks/")
		checkTestEvidence(t, raw, link.TestServer, "httptest.NewServer(httpapi.New(")
		checkTestEvidence(t, raw, link.RequestHelper, "func do(t *testing.T, method, url, body string)")
	}
}

func checkTestEvidence(t *testing.T, raw []byte, evidence Evidence, prefix string) {
	t.Helper()
	digest := sha256.Sum256(raw)
	if evidence.Path != taskdHTTPTestPath || evidence.ContentSHA256 != hex.EncodeToString(digest[:]) ||
		evidence.StartByte < 0 || evidence.EndByte > len(raw) || evidence.StartByte >= evidence.EndByte {
		t.Fatalf("invalid evidence: %+v", evidence)
	}
	reference := raw[evidence.StartByte:evidence.EndByte]
	if !bytes.HasPrefix(reference, []byte(prefix)) {
		t.Fatalf("wrong source reference %q, expected prefix %q", reference, prefix)
	}
}

func TestTestLinkRejectsShadowingMutationAndDynamicTargets(t *testing.T) {
	const testName = "TestPatchMissing404"
	const header = "func TestPatchMissing404(t *testing.T) {\n\tsrv := newServer(t)\n"
	const request = `do(t, http.MethodPatch, srv.URL+"/tasks/ghost", "")`
	cases := []struct{ name, original, replacement string }{
		{"helper shadow", header, header + "\tdo := func(*testing.T, string, string, string) (int,string) { return 404, \"\" }\n"},
		{"import shadow", header, header + "\thttp := new(fakeHTTP)\n"},
		{"method and URL branch recomputed", request, `do(t, method(), srv.URL+dynamicTarget, "")`},
		{"external URL", request, `do(t, http.MethodPatch, "http://example.invalid/tasks/ghost", "")`},
		{"URL mutation", header, header + "\tsrv.URL = other\n"},
		{"server escaped through alias", header, header + "\talias := srv\n\talias.URL = other\n"},
		{"URL escaped by address", header, header + "\taddress := &srv.URL\n\t*address = other\n"},
		{"server overwritten by range", header, header + "\tfor _, srv = range other { }\n"},
		{"unknown server helper", header, strings.Replace(header, "newServer(t)", "anotherServer(t)", 1)},
		{"unbound constructor", "httptest.NewServer(httpapi.New(", "httptest.NewServer(other.New("},
		{"helper overwrites verb", "req, err := http.NewRequest(", "method = http.MethodGet\n\treq, err := http.NewRequest("},
		{"helper changes outbound path", "resp, err := http.DefaultClient.Do(", "req.URL.Path = \"/other\"\n\tresp, err := http.DefaultClient.Do("},
		{"path escape", request, `do(t, http.MethodPatch, srv.URL+"/tasks/../other", "")`},
		{"query or encoded path", request, `do(t, http.MethodPatch, srv.URL+"/tasks/a%2Fb?q=x", "")`},
	}
	fixture := string(taskdTestFixture(t))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(strings.Replace(fixture, tc.original, tc.replacement, 1))
			if string(raw) == fixture {
				t.Fatal("missing mutation site")
			}
			file := parseTaskdTestFile(t, taskdHTTPTestPath, raw)
			links := linkTests([]*parsedFile{file}, knownTestRoutes(), knownTestRegistrations())
			got := selectedTestLinks(links, "PATCH", testName)
			if len(got) != 0 {
				t.Fatalf("unproven test reference: %+v", got)
			}
		})
	}
}

func TestTestLinkSymbolicSuffixRequiresLocalBinding(t *testing.T) {
	const testName = "TestPatchMissing404"
	const header = "func " + testName + "(t *testing.T) {\n\tsrv := newServer(t)\n"
	const request = `srv.URL+"/tasks/ghost"`
	cases := []struct {
		name, packageDecl, localDecl, term string
		want                               bool
	}{
		{"package variable", `var requestSuffix = "../health"`, "", "requestSuffix", false},
		{"package selector root", `var requestSuffix = struct{ ID string }{"../health"}`, "", "requestSuffix.ID", false},
		{"local variable shadows package variable", `var requestSuffix = "../health"`, `var requestSuffix = "ghost"`, "requestSuffix", true},
		{"local selector root shadows package variable", `var requestSuffix = "../health"`, `requestSuffix := struct{ ID string }{"ghost"}`, "requestSuffix.ID", true},
	}
	fixture := string(taskdTestFixture(t))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(fixture, header, header+tc.localDecl+"\n", 1)
			raw = strings.Replace(raw, request, `srv.URL+"/tasks/"+`+tc.term, 1)
			raw += "\n" + tc.packageDecl + "\n"
			file := parseTaskdTestFile(t, taskdHTTPTestPath, []byte(raw))
			links := linkTests([]*parsedFile{file}, knownTestRoutes(), knownTestRegistrations())
			got := selectedTestLinks(links, "PATCH", testName)
			if tc.want {
				if len(got) != 1 || got[0].RequestTargetShape != "symbolic_local_suffix" || got[0].RequestTargetLiteral != "/tasks/" {
					t.Fatalf("expected exactly one local symbolic reference, got %+v", got)
				}
			} else if len(got) != 0 {
				t.Fatalf("package-scoped suffix must not produce a local symbolic reference: %+v", got)
			}
		})
	}
}

func TestTestLinkAcceptsExplicitAliasAndIgnoresLineDirectives(t *testing.T) {
	fixture := string(taskdTestFixture(t))
	aliased := strings.ReplaceAll(fixture, "http.", "wire.")
	aliased = strings.Replace(aliased, `"net/http"`, `wire "net/http"`, 1)
	aliased = strings.Replace(aliased, "\nfunc newServer", "\n//line unrelated_file.go:2\nfunc newServer", 1)
	raw := []byte(aliased)
	file := parseTaskdTestFile(t, taskdHTTPTestPath, raw)
	got := selectedTestLinks(linkTests([]*parsedFile{file}, knownTestRoutes(), knownTestRegistrations()), "PATCH", "")
	if len(got) != 2 {
		t.Fatalf("both verified alias uses should be recognized, got %+v", got)
	}
	checkTestEvidence(t, raw, got[0].Request, "do(t, wire.MethodPatch, srv.URL+")
	checkTestEvidence(t, raw, got[0].TestServer, "httptest.NewServer(")
}

func TestTestLinkDeclinesNestedRegistrationWithoutRecognizedMethod(t *testing.T) {
	file := parseTaskdTestFile(t, taskdHTTPTestPath, taskdTestFixture(t))
	routes := knownTestRoutes()
	regs := append(knownTestRegistrations(),
		routeRegistration{Constructor: routes[0].Constructor, MuxPattern: "/tasks/ghost"})
	got := linkTests([]*parsedFile{file}, routes, regs)
	for _, name := range []string{"TestPatchMissing404", "TestPatchCompletes200AndPersists"} {
		if links := selectedTestLinks(got, "PATCH", name); len(links) != 0 {
			t.Fatalf("parent should not win unknown exact or symbolic registration for %q: %+v", name, links)
		}
	}
	// Unaffected literal paths, such as the GET /tasks/nope request, retain the outer reference.
	if len(selectedTestLinks(got, "GET", "TestGetMissing404")) != 1 {
		t.Fatal("unrelated exact request lost its established reference")
	}
}

func TestTestLinkDeclinesDuplicateHelperAcrossFiles(t *testing.T) {
	file := parseTaskdTestFile(t, taskdHTTPTestPath, taskdTestFixture(t))
	body := []byte("package test\nvar do = func(a,b,c,d any) {}\n")
	other := parseTaskdTestFile(t, "examples/go-taskd/test/another_test.go", body)
	if got := linkTests([]*parsedFile{file, other}, knownTestRoutes(), knownTestRegistrations()); len(got) != 0 {
		t.Fatalf("ambiguous helper should have no links: %+v", got)
	}
}

func TestTestLinkRouteLookupIsScopedToItsBoundConstructor(t *testing.T) {
	file := parseTaskdTestFile(t, taskdHTTPTestPath, taskdTestFixture(t))
	other := Symbol{PackagePath: "example/taskd/internal/otherapi", Name: "New", Kind: "function"}
	routes := append(knownTestRoutes(), Route{Constructor: other, Method: "PATCH", MuxPattern: "/tasks/ghost"})
	regs := append(knownTestRegistrations(), routeRegistration{Constructor: other, MuxPattern: "/tasks/ghost"})
	files := []*parsedFile{file}
	if got := selectedTestLinks(linkTests(files, routes, regs), "PATCH", ""); len(got) != 2 {
		t.Fatalf("different constructor must not cause an ambiguity: %+v", got)
	}
	borrowable := []Route{
		{Constructor: routes[0].Constructor, Method: "GET", MuxPattern: "/tasks/"},
		{Constructor: other, Method: "PATCH", MuxPattern: "/tasks/"},
	}
	regs = append(regs, routeRegistration{Constructor: other, MuxPattern: "/tasks/"})
	if got := selectedTestLinks(linkTests(files, borrowable, regs), "PATCH", ""); len(got) != 0 {
		t.Fatalf("different constructor must not supply a method: %+v", got)
	}
}

func TestTestLinkCollectionStopsAfterOverflowWitness(t *testing.T) {
	var files []*parsedFile
	const requestsPerFile = 256
	for n := 0; n < maxTestLinks/requestsPerFile+2; n++ {
		file := fmt.Sprintf("examples/go-taskd/test/requests_%d_test.go", n)
		files = append(files, parseTaskdTestFile(t, file, repeatedLexicalRequests(n, requestsPerFile)))
	}
	links := linkTests(files, knownTestRoutes(), knownTestRegistrations())
	if len(links) != maxTestLinks+1 {
		t.Fatalf("collection must retain exactly one overflow witness, got %d", len(links))
	}
}

func TestTestLinkAuditsMultipleServerBindingsTogether(t *testing.T) {
	const candidates = 96
	var source strings.Builder
	source.WriteString(strings.TrimSuffix(string(repeatedLexicalRequests(0, 0)), "}\n"))
	source.WriteString("_ = s.URL\n")
	for i := 0; i < candidates; i++ {
		fmt.Fprintf(&source, "srv%d := server0(t)\n", i)
		fmt.Fprintf(&source, "send0(t, http.MethodPatch, srv%d.URL+\"/tasks/server_%d\", \"\")\n", i, i)
	}
	// Later aliases and nested writes suppress already seen lexical URLs for
	// the affected objects only. A server pointer held as-is is an escape.
	source.WriteString("alias := srv17\n_ = alias\n")
	source.WriteString("func() { srv78.URL = \"elsewhere\" }()\n}\n")
	file := parseTaskdTestFile(t, taskdHTTPTestPath, []byte(source.String()))
	links := linkTests([]*parsedFile{file}, knownTestRoutes(), knownTestRegistrations())
	if len(links) != candidates-2 {
		t.Fatalf("got %d links for %d candidates with two invalidated", len(links), candidates)
	}
	for _, link := range links {
		if link.RequestTargetLiteral == "/tasks/server_17" || link.RequestTargetLiteral == "/tasks/server_78" {
			t.Errorf("escaped or written server should not produce %+v", link)
		}
	}
}

func repeatedLexicalRequests(file, requests int) []byte {
	var source strings.Builder
	fmt.Fprintf(&source, `package test
import (
	"net/http"
	"net/http/httptest"
	"testing"
	"example/taskd/internal/httpapi"
)
func server%d(t *testing.T) *httptest.Server { return httptest.NewServer(httpapi.New(nil)) }
func send%d(t *testing.T, method, url, body string) (int, string) {
	r, err := http.NewRequest(method, url, nil)
	if err != nil { t.Fatal(err) }
	resp, err := http.DefaultClient.Do(r)
	if err != nil { t.Fatal(err) }
	return resp.StatusCode, ""
}
func TestMany%d(t *testing.T) {
	s := server%d(t)
`, file, file, file, file)
	line := fmt.Sprintf("send%d(t, http.MethodPatch, s.URL+\"/tasks/one\", \"\")\n", file)
	source.WriteString(strings.Repeat(line, requests))
	source.WriteString("}\n")
	return []byte(source.String())
}
