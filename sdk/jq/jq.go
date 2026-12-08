package jq

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/itchyny/gojq"

	"go.ed.linuxfoundation.org/lfed/sdk/clierr"
)

// Validate reports a --jq expression that does not parse or compile as a
// usage error. A command checks the expression before it does its work,
// so a mistake in the filter does not surface after a change is made.
func Validate(expr string) error {
	_, err := compile(expr)
	return err
}

func compile(expr string) (*gojq.Code, error) {
	query, err := gojq.Parse(expr)
	if err != nil {
		return nil, clierr.Errorf(clierr.Usage, "--jq %q: %w", expr, err)
	}
	code, err := gojq.Compile(query)
	if err != nil {
		return nil, clierr.Errorf(clierr.Usage, "--jq %q: %w", expr, err)
	}
	return code, nil
}

func Evaluate(ctx context.Context, w io.Writer, expr string, doc []byte) error {
	code, err := compile(expr)
	if err != nil {
		return err
	}
	var input any
	if err := json.Unmarshal(doc, &input); err != nil {
		return fmt.Errorf("--jq needs JSON output but the command printed something else: %w", err)
	}
	iter := code.RunWithContext(ctx, input)
	for {
		v, ok := iter.Next()
		if !ok {
			return nil
		}
		if err, isErr := v.(error); isErr {
			return fmt.Errorf("--jq: %w", err)
		}
		if s, isStr := v.(string); isStr {
			if _, err := fmt.Fprintln(w, s); err != nil {
				return err
			}
			continue
		}
		b, err := gojq.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintln(w, string(b)); err != nil {
			return err
		}
	}
}
