package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"forgeos/forge-core/internal/apicontractlexical"
)

type options struct {
	profile, path, captureFile, sourceFile string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	input, err := parseOptions(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	sealed, err := project(input)
	if err != nil {
		fmt.Fprintf(stderr, "forge-api-event-declarations: %v\n", err)
		return 1
	}
	output := append(sealed, '\n')
	n, err := stdout.Write(output)
	if err == nil && n != len(output) {
		err = io.ErrShortWrite
	}
	if err != nil {
		fmt.Fprintf(stderr, "forge-api-event-declarations: write result: %v\n", err)
		return 1
	}
	return 0
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	var result options
	flags := flag.NewFlagSet("forge-api-event-declarations", flag.ContinueOnError)
	flags.SetOutput(stderr)
	textFlag(flags, "profile", "explicit declaration profile", &result.profile)
	textFlag(flags, "path", "exact logical JSON path recorded in the capture (not opened)", &result.path)
	textFlag(flags, "capture-file", "local file containing the exact ADR-0070 source capture", &result.captureFile)
	textFlag(flags, "source-file", "local file containing the exact selected source bytes", &result.sourceFile)
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if flags.NArg() != 0 || flags.NFlag() != 4 {
		err := errors.New("exactly --profile, --path, --capture-file and --source-file are required")
		fmt.Fprintf(stderr, "forge-api-event-declarations: %v\n", err)
		return options{}, err
	}
	return result, nil
}

func textFlag(flags *flag.FlagSet, name, description string, target *string) {
	flags.Func(name, description, func(value string) error {
		if *target != "" || value == "" {
			return fmt.Errorf("--%s must be supplied once with a nonempty value", name)
		}
		*target = value
		return nil
	})
}

func project(input options) ([]byte, error) {
	if input.profile != apicontractlexical.ClosedEventEnvelope202012 &&
		input.profile != apicontractlexical.OpenAPI31PayloadDeclarations {
		return nil, errors.New("explicit supported declaration profile required")
	}
	capture, err := readCapture(input.captureFile)
	if err != nil {
		return nil, fmt.Errorf("read capture: %w", err)
	}
	source, err := readSource(input.sourceFile)
	if err != nil {
		return nil, fmt.Errorf("read source: %w", err)
	}
	return apicontractlexical.Project(apicontractlexical.Request{
		Profile: input.profile, Path: input.path,
		ProjectProduction: capture, ContractSource: source,
	})
}
