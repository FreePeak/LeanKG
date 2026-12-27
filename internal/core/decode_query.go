package core

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/FreePeak/LeanKG/internal/errs"
)

// DecodeQuery reads one query request from the fields a transport carries:
// action and query (strings), limit (a whole number: a JSON number or a Go
// integer from a typed transport) and args (an object of any values, or of
// strings from the proto wire). Absent keys take their zero value. An unknown
// key, a wrong type or a fractional limit is an errs.InvalidParam error,
// whichever transport the request came in on.
func DecodeQuery(fields map[string]any) (QueryRequest, error) {
	var q QueryRequest
	var err error
	if err = refuseUnknownKeys(fields, queryKeys, "args"); err != nil {
		return QueryRequest{}, err
	}
	if q.Action, err = stringField(fields, "action"); err != nil {
		return QueryRequest{}, err
	}
	if q.Query, err = stringField(fields, "query"); err != nil {
		return QueryRequest{}, err
	}
	if q.Limit, err = limitField(fields, "limit"); err != nil {
		return QueryRequest{}, err
	}
	if q.Args, err = argsField(fields, "args"); err != nil {
		return QueryRequest{}, err
	}
	if q.Format, err = stringField(fields, "format"); err != nil {
		return QueryRequest{}, err
	}
	if err = liftAliases(&q); err != nil {
		return QueryRequest{}, err
	}
	switch q.Format {
	case "", FormatJSON:
	case FormatCompact:
		if !Compactable(q.Action) {
			return QueryRequest{}, errs.NewError(errs.InvalidParam, fmt.Sprintf("action %q has no compact form", q.Action), "drop format, or send format=json")
		}
	default:
		return QueryRequest{}, errs.NewError(errs.InvalidParam, fmt.Sprintf("unknown format %q", q.Format), "send format=compact or format=json")
	}
	return q, nil
}

// liftAliases moves a value sent under an older name to its canonical field,
// which wins when both are set. args.format is also how the proto wire, which
// has no format field, asks for one. (args.cmd, the older args.command, is
// read by subCommandKey.)
func liftAliases(q *QueryRequest) error {
	format, hasFormat := q.Args["format"]
	limit, hasLimit := q.Args["limit"]
	if !hasFormat && !hasLimit {
		return nil
	}
	q.Args = maps.Clone(q.Args) // the caller's map is not ours to change
	delete(q.Args, "format")
	delete(q.Args, "limit")
	if q.Format == "" && format != nil {
		s, ok := format.(string)
		if !ok {
			return invalidParam("args.format", "a string")
		}
		q.Format = s
	}
	if limit != nil && limit != "" {
		n, ok := wholeArg(limit)
		if !ok {
			return argTypeError("limit", "a whole number")
		}
		if q.Limit == 0 {
			q.Limit = int(n)
		}
	}
	return nil
}

// queryKeys are the top-level keys of a query request. project selects the
// repository and is read by the transport.
var queryKeys = []string{"action", "query", "limit", "format", "args", "project"}

func isQueryKey(key string) bool {
	return slices.ContainsFunc(queryKeys, func(k string) bool { return strings.EqualFold(k, key) })
}

// webKeys are the top-level keys of the web API's flat form.
var webKeys = []string{"query", "params", "project"}

// refuseUnknownKeys refuses a key that is not in keys, naming where the value
// belongs (bag holds an action's parameters): a dropped key would answer
// another question than the one asked.
func refuseUnknownKeys(fields map[string]any, keys []string, bag string) error {
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		name := strings.ToLower(key)
		if slices.Contains(keys, name) || fields[key] == nil {
			continue
		}
		_, isArg := queryArgNames.Load(name)
		fix := "query takes " + strings.Join(keys, ", ") + "; an action's parameters go in " + bag
		if name == "args" {
			fix = "send it as " + bag
		} else if isArg || slices.Contains(queryKeys, name) {
			fix = "send it as " + bag + "." + name
		} else if i := slices.IndexFunc(keys, func(k string) bool { return editDistance(name, k) <= 2 }); i >= 0 {
			fix = "did you mean " + keys[i] + "?"
		}
		return errs.NewError(errs.InvalidParam, fmt.Sprintf("unknown key %q", key), fix)
	}
	return nil
}

// DecodeWebQuery reads a web API request body, {query, params}, and refuses
// any other top-level key.
func DecodeWebQuery(body map[string]any) (QueryRequest, error) {
	if err := refuseUnknownKeys(body, webKeys, "params"); err != nil {
		return QueryRequest{}, err
	}
	query, err := stringField(body, "query")
	if err != nil {
		return QueryRequest{}, err
	}
	params, err := argsField(body, "params")
	if err != nil {
		return QueryRequest{}, err
	}
	return DecodeQueryParams(query, params)
}

// DecodeQueryParams reads the web API's flat form, {query, params}: params
// names action and limit, and every other key is an action argument.
func DecodeQueryParams(query string, params map[string]any) (QueryRequest, error) {
	args := map[string]any{}
	for k, v := range params {
		if !isFlatReserved(k) {
			args[k] = v
		}
	}
	if len(args) == 0 {
		args = nil
	}
	fields := map[string]any{"query": query, "args": args}
	for _, key := range []string{"action", "limit", "format"} {
		if v, ok := lookup(params, key); ok {
			fields[key] = v
		}
	}
	return DecodeQuery(fields)
}

func isFlatReserved(key string) bool {
	return strings.EqualFold(key, "action") || strings.EqualFold(key, "limit") || strings.EqualFold(key, "format")
}

// lookup returns the value of key: an exact match first, else the first key
// that matches it case-insensitively in sorted order, as encoding/json does
// for struct fields.
func lookup(fields map[string]any, key string) (any, bool) {
	if v, ok := fields[key]; ok {
		return v, true
	}
	var matches []string
	for k := range fields {
		if strings.EqualFold(k, key) {
			matches = append(matches, k)
		}
	}
	if len(matches) == 0 {
		return nil, false
	}
	sort.Strings(matches)
	return fields[matches[0]], true
}

func invalidParam(key, want string) error {
	return errs.NewError(errs.InvalidParam, fmt.Sprintf("%s must be %s", key, want), "send "+key+" as "+want)
}

// badValue is a parameter the engine cannot use, with the fix that fits it.
func badValue(cause, fix string) error { return errs.NewError(errs.InvalidParam, cause, fix) }

// needSymbol refuses a graph question about nothing: it would be answered "not
// found".
func needSymbol(verb, symbol string) error {
	if strings.TrimSpace(symbol) != "" {
		return nil
	}
	return missing("query "+verb+" requires a symbol in query", "send query: the symbol or file to ask about")
}

// missing is a request without a value the action needs.
func missing(cause, fix string) error { return errs.NewError(errs.MissingParam, cause, fix) }

func stringField(fields map[string]any, key string) (string, error) {
	v, ok := lookup(fields, key)
	if !ok || v == nil {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", invalidParam(key, "a string")
	}
	return s, nil
}

func limitField(fields map[string]any, key string) (int, error) {
	v, ok := lookup(fields, key)
	if !ok || v == nil {
		return 0, nil
	}
	switch n := v.(type) {
	case int:
		return n, nil
	case int32:
		return int(n), nil
	case int64:
		return int(n), nil
	case float64:
		if n != math.Trunc(n) || n < math.MinInt || n > math.MaxInt {
			return 0, invalidParam(key, "a whole number")
		}
		return int(n), nil
	}
	return 0, invalidParam(key, "a whole number")
}

func argsField(fields map[string]any, key string) (map[string]any, error) {
	v, ok := lookup(fields, key)
	if !ok || v == nil {
		return nil, nil
	}
	switch a := v.(type) {
	case map[string]any:
		return a, nil
	case map[string]string:
		out := make(map[string]any, len(a))
		for k, s := range a {
			out[k] = s
		}
		return out, nil
	}
	return nil, invalidParam(key, "an object")
}
