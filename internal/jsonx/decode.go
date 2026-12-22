package jsonx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"naslo/internal/errs"
)

// MaxNestingDepth is the JSON nesting budget: depth beyond 16 is rejected.
const MaxNestingDepth = 16

// DecodeStrict decodes one JSON document into v under the JSON discipline:
// duplicate object keys, unknown fields (against the Go type's schema),
// trailing data and nesting beyond MaxNestingDepth are all rejected with a
// typed SCHEMA_INVALID error. Empty input is rejected.
func DecodeStrict(raw []byte, v any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "document is empty")
	}
	if err := checkJSONShape(raw); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("document rejected: %v", err))
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("document rejected: %v", err))
	}
	if dec.More() {
		return errs.E(errs.CodeSchemaInvalid, "document has trailing data")
	}
	return nil
}

// shapeFrame tracks one open container during the token walk.
type shapeFrame struct {
	isObject  bool
	keys      map[string]struct{}
	expectKey bool
}

// checkJSONShape walks the raw document with a token stream to reject
// duplicate object keys and over-deep nesting — both invisible to a plain
// struct decode.
func checkJSONShape(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	frames := []shapeFrame{{}} // top-level scalar frame
	depth := 0
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		if d, isDelim := tok.(json.Delim); isDelim {
			switch d {
			case '{':
				depth++
				if depth > MaxNestingDepth {
					return fmt.Errorf("nesting depth exceeds %d", MaxNestingDepth)
				}
				frames = append(frames, shapeFrame{isObject: true, keys: map[string]struct{}{}, expectKey: true})
			case '[':
				depth++
				if depth > MaxNestingDepth {
					return fmt.Errorf("nesting depth exceeds %d", MaxNestingDepth)
				}
				frames = append(frames, shapeFrame{})
			default: // '}' or ']'
				depth--
				frames = frames[:len(frames)-1]
				if len(frames) > 0 {
					top := &frames[len(frames)-1]
					if top.isObject {
						top.expectKey = true // a composite value just completed
					}
				}
			}
			continue
		}
		top := &frames[len(frames)-1]
		if top.isObject && top.expectKey {
			key, ok := tok.(string)
			if !ok {
				return errors.New("object key is not a string")
			}
			if _, dup := top.keys[key]; dup {
				return fmt.Errorf("duplicate object key %q", key)
			}
			top.keys[key] = struct{}{}
			top.expectKey = false
			continue
		}
		if top.isObject {
			top.expectKey = true // plain value completed inside an object
		}
	}
	if len(frames) != 1 {
		return errors.New("unexpected trailing data")
	}
	return nil
}
