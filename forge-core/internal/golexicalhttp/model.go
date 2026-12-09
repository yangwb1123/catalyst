// Package golexicalhttp extracts bounded, declared Go HTTP relations from
// explicit source observations. It does not select a build or execute Go.
package golexicalhttp

// Evidence binds a source range to exact caller-supplied bytes. Offsets are
// zero-based and half-open, and ignore Go's //line position adjustments.
type Evidence struct {
	ContentSHA256 string `json:"content_sha256"`
	EndByte       int    `json:"end_byte"`
	Path          string `json:"path"`
	StartByte     int    `json:"start_byte"`
}

// Symbol identifies a lexical declaration, not a runtime dispatch target.
type Symbol struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	PackagePath string `json:"package_path"`
	Receiver    string `json:"receiver"`
}

// CallRef records an exact selector for a known static declaration. An
// interface method declaration is never a concrete or runtime callee.
type CallRef struct {
	Declaration Symbol   `json:"declaration"`
	Use         Evidence `json:"use"`
	Definition  Evidence `json:"definition"`
}

// routeRegistration preserves an observed literal registration even where the
// handler's HTTP method partition is outside this extractor's grammar.
type routeRegistration struct {
	Constructor Symbol   `json:"constructor"`
	Handler     Symbol   `json:"handler"`
	MuxPattern  string   `json:"mux_pattern"`
	Source      Evidence `json:"source"`
}

// Route is the declared connection between a literal ServeMux registration
// and a method-dispatch case, not an exhaustive routing or API contract.
type Route struct {
	Constructor           Symbol    `json:"constructor"`
	ConstructorDefinition Evidence  `json:"constructor_definition"`
	Handler               Symbol    `json:"handler"`
	HandlerDefinition     Evidence  `json:"handler_definition"`
	Method                string    `json:"method"`
	MuxPattern            string    `json:"mux_pattern"`
	Registration          Evidence  `json:"registration"`
	Branch                Evidence  `json:"branch"`
	Calls                 []CallRef `json:"calls"`
}

// TestLink is a lexical request reference. It is not a verification outcome.
type TestLink struct {
	Test                 Symbol   `json:"test"`
	TestDefinition       Evidence `json:"test_definition"`
	Constructor          Symbol   `json:"constructor"`
	Method               string   `json:"method"`
	MuxPattern           string   `json:"mux_pattern"`
	RequestTargetShape   string   `json:"request_target_shape"`
	RequestTargetLiteral string   `json:"request_target_literal"`
	Request              Evidence `json:"request"`
	TestServer           Evidence `json:"test_server"`
	RequestHelper        Evidence `json:"request_helper"`
}
