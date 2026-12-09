// Package golexicalhttpcmd is the explicit local adapter for Go HTTP lexical
// projection. It does no writes, interpretation by the compiler, or testing.
package golexicalhttpcmd

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"time"

	"forgeos/forge-core/internal/gitworktreesource"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/gopackagedependencyobservationproducer"
)

const usage = `usage:
  forge-go-lexical-http snapshot|graph --repo REAL_ABS_REPO --module REL_DIR --run ID --project ID
  forge-go-lexical-http trace|graph-trace --repo REAL_ABS_REPO --module REL_DIR --run ID --project ID --constructor-package IMPORT --constructor-name NAME --method METHOD --pattern MUX_PATH
`

type captureFunc func(context.Context, string, string, string) (
	*gopackagedependencyobservationproducer.Production, []gitworktreesource.RegularFile, error)

type options struct {
	root, module, run, project string
	query                      *golexicalhttp.Query
	composed                   bool
}

func Command(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return command(ctx, args, stdout, stderr, gopackagedependencyobservationproducer.ProduceWithSelectedSource)
}

func command(ctx context.Context, args []string, stdout, stderr io.Writer, capture captureFunc) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		_, _ = io.WriteString(stderr, usage)
		return 0
	}
	opts, err := parse(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "forge-go-lexical-http: %v\n%s", err, usage)
		return 2
	}
	payload, err := observe(ctx, opts, capture)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "forge-go-lexical-http: observation failed: %v\n", err)
		return 1
	}
	encoded, err := encodeCommandPayload(payload)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "forge-go-lexical-http: could not encode projection")
		return 1
	}
	if written, err := stdout.Write(encoded); err != nil || written != len(encoded) {
		_, _ = fmt.Fprintln(stderr, "forge-go-lexical-http: could not write complete projection")
		return 1
	}
	return 0
}

func encodeCommandPayload(value any) ([]byte, error) {
	// These are the already encoded bytes of a local immutable projection.
	// Re-marshaling RawMessage could HTML-escape its canonical source paths.
	if raw, ok := value.(json.RawMessage); ok {
		return raw, nil
	}
	return json.Marshal(value)
}

func observe(ctx context.Context, opts options, capture captureFunc) (any, error) {
	// The deadline bounds external observation. The pure binder and extractor
	// independently bound material and computation, not wall-clock time.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	production, material, err := capture(ctx, opts.root, opts.module, opts.run)
	if err != nil {
		return nil, err
	}
	sourceFiles := make([]golexicalhttp.SourceFile, 0, len(material))
	for _, file := range material {
		sourceFiles = append(sourceFiles, golexicalhttp.SourceFile{Path: file.Path, Content: file.Content})
	}
	bound, err := golexicalhttp.Bind(production.ProductionJSON(), sourceFiles)
	if err != nil {
		return nil, err
	}
	projection, err := golexicalhttp.Extract(bound, opts.project)
	if err != nil {
		return nil, err
	}
	if opts.composed {
		composite, err := golexicalhttp.Compose(projection)
		if err != nil {
			return nil, err
		}
		if opts.query != nil {
			trace, err := golexicalhttp.TraceComposite(composite, *opts.query)
			if err != nil {
				return nil, err
			}
			encoded, err := trace.JSON()
			return json.RawMessage(encoded), err
		}
		encoded, err := composite.JSON()
		return json.RawMessage(encoded), err
	}
	if opts.query != nil {
		return golexicalhttp.Trace(projection, *opts.query)
	}
	encoded, err := projection.SnapshotJSON()
	return json.RawMessage(encoded), err
}

func parse(args []string) (options, error) {
	var opts options
	if len(args) == 0 {
		return opts, fmt.Errorf("expected snapshot, trace, graph, or graph-trace")
	}
	switch args[0] {
	case "snapshot", "trace":
	case "graph", "graph-trace":
		opts.composed = true
	default:
		return opts, fmt.Errorf("expected snapshot, trace, graph, or graph-trace")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	exactFlag(flags, "repo", &opts.root)
	exactFlag(flags, "module", &opts.module)
	exactFlag(flags, "run", &opts.run)
	exactFlag(flags, "project", &opts.project)
	if args[0] == "trace" || args[0] == "graph-trace" {
		opts.query = &golexicalhttp.Query{}
		exactFlag(flags, "constructor-package", &opts.query.ConstructorPackage)
		exactFlag(flags, "constructor-name", &opts.query.ConstructorName)
		exactFlag(flags, "method", &opts.query.Method)
		exactFlag(flags, "pattern", &opts.query.MuxPattern)
	}
	if err := flags.Parse(args[1:]); err != nil || flags.NArg() != 0 ||
		opts.root == "" || opts.module == "" || opts.run == "" {
		return options{}, fmt.Errorf("invalid or incomplete explicit arguments")
	}
	if err := golexicalhttp.ValidateSelection(opts.project, opts.query); err != nil {
		return options{}, err
	}
	return opts, nil
}

func exactFlag(flags *flag.FlagSet, name string, target *string) {
	set := false
	flags.Func(name, "required explicit value", func(value string) error {
		if set || value == "" {
			return fmt.Errorf("duplicate or empty flag")
		}
		set, *target = true, value
		return nil
	})
}
