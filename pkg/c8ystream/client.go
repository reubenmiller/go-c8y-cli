package c8ystream

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydefaults"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/requestutil"
)

// WithProcessingMode applies the request processing mode to the context. The
// v2 core reads it from the context and sets the X-Cumulocity-Processing-Mode
// header on every request it governs. The explicit --processingMode flag wins;
// otherwise the session/config default (settings.defaults.processingMode) is
// applied so a session can pin a mode for all its commands.
func WithProcessingMode(ctx context.Context, cmd *cobra.Command, cfg *config.Config) context.Context {
	mode := ""
	if v, err := cmd.Flags().GetString(flags.FlagProcessingModeName); err == nil && v != "" {
		mode = strings.ToUpper(v)
	} else if cfg != nil {
		mode = cfg.GetProcessingMode()
	}
	return withProcessingMode(ctx, mode)
}

func withProcessingMode(ctx context.Context, mode string) context.Context {
	if mode == "" {
		return ctx
	}
	return apiv2.WithProcessingMode(ctx, types.ProcessingMode(strings.ToUpper(mode)))
}

// WithExtraRequestOptions applies the CLI's global custom headers (--header) to
// the context. The v2 core reads them from the context and adds them to every
// request it governs, so they show up in dry-run output and are sent on real
// requests, matching the v1 request handler, which applied these globals to all
// outgoing requests. See withCustomQueryParams for --customQueryParam.
func WithExtraRequestOptions(ctx context.Context, cfg *config.Config) context.Context {
	if cfg == nil {
		return ctx
	}
	headers := parseKeyValues(cfg.GetHeader())
	if len(headers) > 0 {
		ctx = apiv2.WithExtraHeaders(ctx, headers)
	}
	if cfg.IgnoreAcceptHeader() {
		ctx = apiv2.WithNoAccept(ctx, true)
	}
	ctx = apiv2.WithRequestHook(ctx, requestDefaults(cfg))
	// an Authorization given with --header wins over the one of the session, as
	// in v2.60.0
	for name, value := range headers {
		if strings.EqualFold(name, "Authorization") {
			ctx = apiv2.WithRequestHook(ctx, func(req *http.Request) error {
				req.Header.Set("Authorization", value)
				return nil
			})
		}
	}
	return ctx
}

// withCustomQueryParams adds the custom query parameters (--customQueryParam, or
// the setting) to the requests of a call. As in v2.60.0 the parameters of the
// command win ("--customQueryParam source=11 --device 12" is for device 12), and
// the lookups of names are left as they are. It must be the last hook, so that
// it sees the page size.
func withCustomQueryParams(ctx context.Context, cfg *config.Config, cmd *cobra.Command) context.Context {
	if cfg == nil {
		return ctx
	}
	params := parseQueryParams(cfg.GetQueryParameters())
	if len(params) == 0 {
		return ctx
	}
	// the parameters of "c8y api" are part of the path, and v2.60.0 replaced them
	replace := cmd.CommandPath() == "c8y api"
	return apiv2.WithRequestHook(ctx, func(req *http.Request) error {
		if req.URL == nil || apiv2.IsResolutionContext(req.Context()) {
			return nil
		}
		if params.Has("revert") && !cmd.Flags().Changed("revert") {
			// the SDK sends revert=false when --revert is not given
			if err := DropRevertFalse(req); err != nil {
				return err
			}
		}
		query := req.URL.Query()
		for _, key := range slices.Sorted(maps.Keys(params)) {
			if query.Has(key) {
				if !replace || key == "pageSize" {
					continue
				}
				removeQueryParam(req.URL, key)
			}
			for _, value := range params[key] {
				insertQueryParam(req.URL, key, value)
			}
		}
		return nil
	})
}

// requestDefaults returns the request hook which gives every request the
// headers v2.59.0 sent, whichever way the SDK built it. The hook runs on the
// final request, before a dry run renders it and before it is sent:
//
//   - Accept: application/json when the request has none (some SDK calls, e.g.
//     the inventory lists and deletes, set no Accept header). --noAccept sends
//     none.
//   - not the Accept-Encoding of the SDK's HTTP client ("gzip, deflate").
//     Without it the transport asks for "gzip" and decodes the response, as
//     v2.59.0 did (and sends nothing with settings.http.compression=false). An
//     Accept-Encoding given with --header is sent, as in v2.59.0.
func requestDefaults(cfg *config.Config) func(*http.Request) error {
	return func(req *http.Request) error {
		if cfg == nil || !cfg.IgnoreAcceptHeader() {
			if req.Header.Get("Accept") == "" {
				req.Header.Set("Accept", types.MimeTypeApplicationJSON)
			}
		}
		if req.Header.Get("Accept-Encoding") == requestutil.ClientAcceptEncoding {
			req.Header.Del("Accept-Encoding")
		}
		return nil
	}
}

// defaultPageSizeHook returns the request hook which adds pageSize=<n> to a GET
// request that has none. v2.59.0 sent the page size on every GET request of a
// command, also on the ones which return one object (get by id, count, ...),
// e.g. "GET /inventory/managedObjects/12?pageSize=20". A request which has a
// pageSize (a list) is left as it is. The parameter is inserted in sorted
// position, so the other parameters keep their encoding.
func defaultPageSizeHook(pageSize int) func(*http.Request) error {
	return func(req *http.Request) error {
		if req.Method != http.MethodGet || req.URL == nil {
			return nil
		}
		param := "pageSize=" + strconv.Itoa(pageSize)
		if req.URL.RawQuery == "" {
			req.URL.RawQuery = param
			return nil
		}
		parts := strings.Split(req.URL.RawQuery, "&")
		insertAt := len(parts)
		for i, part := range parts {
			key, _, _ := strings.Cut(part, "=")
			if key == "pageSize" {
				return nil
			}
			if key > "pageSize" && insertAt == len(parts) {
				insertAt = i
			}
		}
		parts = append(parts[:insertAt], append([]string{param}, parts[insertAt:]...)...)
		req.URL.RawQuery = strings.Join(parts, "&")
		return nil
	}
}

// noPageSize is the page size which Pagination gives a list when the page
// size is the platform's default (the setting or --pageSize is blank, 0 or 5,
// and there is no --includeAll), and which dropNoPageSizeHook removes from its
// requests: v2.59.0 sent no pageSize then, so the platform's default page size
// (5) applied. The SDK sends a page size on every list (2000 when it has
// none), and it needs the size of the pages the server returns to read
// --totalPages N pages. A request without pageSize=5 reads the same items as
// one with it.
const noPageSize = c8ydefaults.PageSize

// dropNoPageSizeHook returns the request hook which removes the pageSize that
// stands for no page size (see noPageSize).
func dropNoPageSizeHook() func(*http.Request) error {
	param := "pageSize=" + strconv.Itoa(noPageSize)
	return func(req *http.Request) error {
		if req.Method != http.MethodGet || req.URL == nil || !strings.Contains(req.URL.RawQuery, param) {
			return nil
		}
		parts := strings.Split(req.URL.RawQuery, "&")
		kept := parts[:0]
		for _, part := range parts {
			if part != param {
				kept = append(kept, part)
			}
		}
		req.URL.RawQuery = strings.Join(kept, "&")
		return nil
	}
}

// WithQueryParam returns ctx with an additional query parameter for the
// requests made under it. Use it for legacy CLI parameters that a typed SDK
// options struct deliberately does not expose (e.g. measurements list
// --fragmentType/--unit). An empty value is a no-op.
func WithQueryParam(ctx context.Context, key, value string) context.Context {
	if value == "" {
		return ctx
	}
	merged := url.Values{}
	existing, _ := apiv2.ExtraQueryParamsFromContext(ctx)
	for k, vs := range existing {
		merged[k] = append([]string(nil), vs...)
	}
	merged.Add(key, value)
	return apiv2.WithExtraQueryParams(ctx, merged)
}

// WithHeaderParam returns ctx with an additional request header for the
// requests made under it, merging with (not replacing) any globally configured
// --header values. Use it for legacy CLI parameters that map to a header the
// typed SDK options deliberately do not expose (e.g. measurements list --unit →
// X-Cumulocity-System-Of-Units). An empty value is a no-op.
func WithHeaderParam(ctx context.Context, key, value string) context.Context {
	if value == "" {
		return ctx
	}
	merged := map[string]string{}
	existing, _ := apiv2.ExtraHeadersFromContext(ctx)
	maps.Copy(merged, existing)
	merged[key] = value
	return apiv2.WithExtraHeaders(ctx, merged)
}

// parseKeyValues parses "Key: Value" entries (a single setting may carry several
// comma-separated pairs, e.g. --header "A: 1, B: 2") into a map.
func parseKeyValues(entries []string) map[string]string {
	out := make(map[string]string)
	for _, entry := range entries {
		for _, pair := range strings.Split(entry, ",") {
			if k, v, ok := splitKeyValue(pair); ok {
				out[k] = v
			}
		}
	}
	return out
}

// parseQueryParams parses "key: value" / "key=value" entries into url.Values.
func parseQueryParams(entries []string) url.Values {
	out := url.Values{}
	for _, entry := range entries {
		if k, v, ok := splitKeyValue(entry); ok {
			out.Add(k, v)
		}
	}
	return out
}

// splitKeyValue splits "key: value" or "key=value" on the first delimiter,
// trimming surrounding whitespace. Returns ok=false when no key is found.
func splitKeyValue(s string) (key, value string, ok bool) {
	i := strings.IndexAny(s, ":=")
	if i < 0 {
		return "", "", false
	}
	key = strings.TrimSpace(s[:i])
	value = strings.TrimSpace(s[i+1:])
	if key == "" {
		return "", "", false
	}
	return key, value, true
}

// DropRevertFalse is a request hook which removes the revert=false query
// parameter of a request: the SDK always sends it, v2.59.0 sent revert only
// when it was given.
func DropRevertFalse(req *http.Request) error {
	if req.URL == nil || !strings.Contains(req.URL.RawQuery, "revert=false") {
		return nil
	}
	params := strings.Split(req.URL.RawQuery, "&")
	kept := params[:0]
	for _, p := range params {
		if p != "revert=false" {
			kept = append(kept, p)
		}
	}
	req.URL.RawQuery = strings.Join(kept, "&")
	return nil
}

// boolQueryFlags are the boolean flags which are query parameters of the
// request, and the name of the parameter of each. See withBoolQueryFlags.
var boolQueryFlags = map[string]string{
	"cascade":           "cascade",
	"hasVersions":       "hasVersions",
	"onlyDevices":       "onlyDevices",
	"onlyRoots":         "onlyRoots",
	"resolved":          "resolved",
	"revert":            "revert",
	"skipChildrenNames": "skipChildrenNames",
	"unsubscribeAll":    "force",
	"withChildren":      "withChildren",
	"withChildrenCount": "withChildrenCount",
	"withDeleted":       "withDeleted",
	"withDeviceUser":    "withDeviceUser",
	"withGroups":        "withGroups",
	"withLatestValues":  "withLatestValues",
	"withParent":        "withParent",
	"withParents":       "withParents",
	"withSourceAssets":  "withSourceAssets",
	"withSourceDevices": "withSourceDevices",
	"withSubusersCount": "withSubusersCount",
}

// clientSideBoolFlags are the flags of boolQueryFlags which a command turns
// into something else than the query parameter.
var clientSideBoolFlags = []string{
	"devices listChildren --withChildren", // the output of the command
	"inventory find --onlyDevices",        // a part of the query language filter
}

// withBoolQueryFlags makes sure that a boolean filter or option which was given
// as false is in the query of the requests of the command (e.g.
// "alarms deleteCollection --resolved=false"). Most options of the SDK are a
// plain bool, which is not sent when false, so that the request would be wider
// than asked for. The lookups of names are left as they are.
//
// True is not added: the SDK sends it, and leaves it out on purpose for the
// pages of --includeAll which need the order of the platform.
func withBoolQueryFlags(ctx context.Context, cmd *cobra.Command) context.Context {
	params := url.Values{}
	command := strings.TrimPrefix(cmd.CommandPath(), "c8y ")
	for name, param := range boolQueryFlags {
		if slices.Contains(clientSideBoolFlags, command+" --"+name) {
			continue
		}
		f := cmd.Flags().Lookup(name)
		if f == nil || !f.Changed || f.Value.Type() != "bool" || f.Value.String() != "false" {
			continue
		}
		params.Set(param, "false")
	}
	if len(params) == 0 {
		return ctx
	}
	return apiv2.WithRequestHook(ctx, func(req *http.Request) error {
		if req.URL == nil || apiv2.IsResolutionContext(req.Context()) {
			return nil
		}
		query := req.URL.Query()
		for param := range params {
			if !query.Has(param) {
				insertQueryParam(req.URL, param, params.Get(param))
			}
		}
		return nil
	})
}

// removeQueryParam removes a parameter, the others keep their order and encoding.
func removeQueryParam(u *url.URL, key string) {
	parts := slices.DeleteFunc(strings.Split(u.RawQuery, "&"), func(part string) bool {
		name, _, _ := strings.Cut(part, "=")
		name, err := url.QueryUnescape(name)
		return err == nil && name == key
	})
	u.RawQuery = strings.Join(parts, "&")
}

// insertQueryParam adds a parameter in sorted position, so that the other
// parameters keep their order and encoding.
func insertQueryParam(u *url.URL, key, value string) {
	param := url.QueryEscape(key) + "=" + url.QueryEscape(value)
	if u.RawQuery == "" {
		u.RawQuery = param
		return
	}
	parts := strings.Split(u.RawQuery, "&")
	at := slices.IndexFunc(parts, func(part string) bool {
		name, _, _ := strings.Cut(part, "=")
		return name > key
	})
	if at < 0 {
		at = len(parts)
	}
	u.RawQuery = strings.Join(slices.Insert(parts, at, param), "&")
}
