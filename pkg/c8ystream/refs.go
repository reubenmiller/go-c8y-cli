package c8ystream

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	c8ydata "github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/matcher"
)

// The forms of a value which say what it is (see ObjectRef).
const (
	schemeID         = c8ydata.SchemeID
	schemeName       = c8ydata.SchemeName
	schemeExternalID = c8ydata.SchemeExternalID
	schemeQuery      = c8ydata.SchemeQuery
)

// explicitRef reads a value which starts with one of the schemes and a ":" or
// another delimiter, see c8ydata.SplitReference. The form is one reference, also
// when it holds a comma. The rest is the one of the ":" form.
func explicitRef(value string, schemes ...string) (scheme, rest string, ok bool) {
	scheme, rest, ok = c8ydata.SplitReference(value)
	return scheme, rest, ok && slices.Contains(schemes, scheme)
}

// IsObjectForm reports whether the value is one of the forms "id:<id>",
// "name:<name>", "ext:<type>:<external id>" or "query:<inventory query>".
func IsObjectForm(value string) bool {
	_, _, ok := explicitRef(value, schemeID, schemeName, schemeExternalID, schemeQuery)
	return ok
}

// NameOrID turns the value of a flag into a go-c8y resolver reference: all
// digits is an id and anything else is a name, as in v2.60.0. "id:<id>" and
// "name:<name>" say what the value is, e.g. "name:123" is a name. Any other
// text with a ":" is a name and never a reference of the SDK. A comma list picks
// its first id, else its first part as a name. Empty in, empty out.
//
// It is for objects without an external id (applications, user groups, ...).
// Use ObjectRef or DeviceRef for a managed object.
func NameOrID(value string) string {
	if scheme, rest, ok := explicitRef(value, schemeID, schemeName); ok {
		// "id:" stays as it is and fails: as an empty value it would be left out
		// of the request, and a delete would lose its filter
		if scheme == schemeID {
			rest = strings.TrimSpace(rest)
			if rest != "" && c8ydata.IsID(rest) {
				return rest
			}
		}
		return scheme + ":" + rest
	}
	return PlainNameOrID(value)
}

// PlainNameOrID is NameOrID without the forms, for a flag whose value is also
// written into the request as a name (e.g. the --software of an install): a
// prefix is part of the name.
func PlainNameOrID(value string) string {
	value = firstOfList(value, c8ydata.IsID)
	if value == "" || c8ydata.IsID(value) {
		return value
	}
	return "name:" + value
}

// ObjectRef is NameOrID for a flag which takes a managed object. It also accepts
// "ext:<type>:<external id>" and "query:<inventory query>".
func ObjectRef(value string) string {
	if scheme, rest, ok := explicitRef(value, schemeExternalID, schemeQuery); ok {
		return scheme + ":" + rest
	}
	return NameOrID(value)
}

// AsID is the value of a flag which takes an id and no plain name: the text is
// sent as it is, as in v2.60.0 (a comma list picks its first id, else its first
// part). The forms of ObjectRef are not read, see ObjectID.
func AsID(value string) string {
	return firstOfList(value, c8ydata.IsID)
}

// IDRef is AsID for an argument of the SDK which also accepts references: the
// forms of ObjectRef are kept, and any other text with a ":" is marked as an id.
func IDRef(value string) string {
	if IsObjectForm(value) {
		return ObjectRef(value)
	}
	value = AsID(value)
	if strings.Contains(value, ":") {
		return "id:" + value
	}
	return value
}

// ObjectID returns the id of a value given in one of the forms of ObjectRef.
// Any other value is returned as it is, for a flag which takes an id and no
// plain name when the SDK does not resolve references.
func ObjectID(ctx context.Context, client *apiv2.Client, value string) (string, error) {
	if !IsObjectForm(value) {
		return value, nil
	}
	return client.ManagedObjects.ResolveID(apiv2.ResolutionContext(ctx), ObjectRef(value), nil)
}

// DeviceRef is ObjectRef for a flag which takes a device: a name, an external id
// and a query only match a managed object which is a device
// (has(c8y_IsDevice)), as a name in v2.60.0.
func DeviceRef(value string) string {
	ref := ObjectRef(value)
	switch scheme, rest, _ := strings.Cut(ref, ":"); scheme {
	case schemeName:
		return managedobjects.ByDeviceName(rest)
	case schemeExternalID:
		return managedobjects.SchemeDeviceExternalID + ":" + rest
	case schemeQuery:
		return managedobjects.ByDeviceQuery(rest)
	}
	return ref
}

// BodyRefs turns the references at the given paths of a request body into names
// or ids, see ObjectRef. The SDK resolves them when it sends the body.
func BodyRefs(body []byte, paths ...string) (json.RawMessage, error) {
	for _, path := range paths {
		value := gjson.GetBytes(body, path)
		if value.Type != gjson.String || value.Str == "" || c8ydata.IsID(value.Str) {
			continue
		}
		var err error
		ref := ObjectRef
		if path == "source.id" || path == "deviceId" {
			ref = DeviceRef
		}
		if body, err = sjson.SetBytes(body, path, ref(value.Str)); err != nil {
			return nil, err
		}
	}
	return json.RawMessage(body), nil
}

// AgentBodyRef replaces a name at "agentId" of a request body with the id of the
// agent, as v2.60.0. The SDK would also accept a device which is not an agent.
func AgentBodyRef(ctx context.Context, client *apiv2.Client, body []byte) (json.RawMessage, error) {
	value := gjson.GetBytes(body, "agentId")
	if value.Type != gjson.String || value.Str == "" || c8ydata.IsID(value.Str) {
		return json.RawMessage(body), nil
	}
	id, err := client.Agents.ResolveID(apiv2.ResolutionContext(ctx), ObjectRef(value.Str), nil)
	if err != nil {
		return nil, err
	}
	body, err = sjson.SetBytes(body, "agentId", id)
	return json.RawMessage(body), err
}

// firstOfList returns the value without surrounding space. Of a comma list it
// returns the first part which is an id, else the first part which is not empty.
//
// A value which would be trimmed to nothing (white space, or only commas) is
// returned as it is given: a reference which is dropped widens the request (e.g.
// "deleteCollection --device ' '" would delete for every device), so it is
// looked up as a name and fails.
func firstOfList(value string, isID func(string) bool) string {
	given := value
	value = strings.TrimSpace(value)
	if value == "" {
		return given
	}
	if !strings.Contains(value, ",") {
		return value
	}
	first := ""
	for part := range strings.SplitSeq(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if isID(part) {
			return part
		}
		if first == "" {
			first = part
		}
	}
	if first == "" {
		return given
	}
	return first
}

// UserGroupID returns the id of a user group of the tenant. An id (also as
// "id:<id>") is used as is. A name is matched as in v2.60.0: against one page of 2000 groups,
// ignoring the case, with "*" as wildcard, and the first match is used.
func UserGroupID(ctx context.Context, client *apiv2.Client, tenant, value string) (string, error) {
	name, isName := strings.CutPrefix(NameOrID(value), "name:")
	if !isName {
		// an id, or an empty value (which is an error of the SDK)
		return client.UserGroups.ResolveID(apiv2.WithTenant(ctx, tenant), name, nil)
	}
	if strings.TrimSpace(name) == "" && IsObjectForm(value) {
		return "", core.EmptyReference("user group reference")
	}
	res := client.UserGroups.List(apiv2.ResolutionContext(ctx), usergroups.ListOptions{
		Tenant:            tenant,
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
	})
	if res.Err != nil {
		return "", core.WrapLookup("user group", "name:"+name, res.Err)
	}
	for group, err := range res.Items() {
		if err != nil {
			return "", core.WrapLookup("user group", "name:"+name, err)
		}
		if matched, _ := matcher.MatchWithWildcards(group.Name(), name); matched {
			return group.ID(), nil
		}
	}
	return "", core.WrapLookup("user group", "name:"+name,
		core.NewNameNotFoundError("user group", name, "user group not found with name: %s", name))
}

// CertificateFingerprint returns the fingerprint of a trusted certificate of
// the tenant. A fingerprint is used as is. Anything else is matched as in
// v2.60.0 against the names and fingerprints of the certificates, ignoring the
// case, with "*" as wildcard, and the first match is used.
func CertificateFingerprint(ctx context.Context, client *apiv2.Client, tenant, value string) (string, error) {
	ref := firstOfList(value, trustedcertificates.IsFingerprint)
	if ref == "" || trustedcertificates.IsFingerprint(ref) {
		// an empty value is an error of the SDK
		return client.TrustedCertificates.ResolveID(apiv2.WithTenant(ctx, tenant), ref, nil)
	}
	opt := trustedcertificates.ListOptions{Tenant: tenant}
	opt.PageSize = 100
	for cert, err := range client.TrustedCertificates.ListAll(apiv2.ResolutionContext(ctx), opt).Items() {
		if err != nil {
			return "", core.WrapLookup("trusted certificate", ref, err)
		}
		nameMatch, _ := matcher.MatchWithWildcards(cert.Name(), ref)
		fingerprintMatch, _ := matcher.MatchWithWildcards(cert.Fingerprint(), ref)
		if nameMatch || fingerprintMatch {
			return cert.Fingerprint(), nil
		}
	}
	return "", core.WrapLookup("trusted certificate", ref,
		core.NewNameNotFoundError("trusted certificate", ref, "trusted certificate not found: %s", ref))
}
