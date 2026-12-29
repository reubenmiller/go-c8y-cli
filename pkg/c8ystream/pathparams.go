package c8ystream

import (
	"errors"
	"fmt"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
)

// pathParam is a flag which fills a placeholder of the url path of a command.
type pathParam struct {
	flag        string
	placeholder string
}

// pathParams are the path parameters of the commands, in the order of the url.
// v2.60.0 built the path from them and reported the placeholders without a
// value as "missing required parameters. [a b]" (exit code 100).
var pathParams = map[string][]pathParam{
	"inventory children create":                      {{"id", "id"}, {"childType", "childType"}},
	"inventory children get":                         {{"id", "id"}, {"childType", "childType"}, {"child", "child"}},
	"inventory children list":                        {{"id", "id"}, {"childType", "childType"}},
	"inventory additions get":                        {{"id", "id"}, {"child", "child"}},
	"inventory additions unassign":                   {{"id", "id"}, {"child", "child"}},
	"inventory assets get":                           {{"id", "id"}, {"child", "child"}},
	"systemoptions get":                              {{"category", "category"}, {"key", "key"}},
	"tenantoptions delete":                           {{"category", "category"}, {"key", "key"}},
	"tenantoptions get":                              {{"category", "category"}, {"key", "key"}},
	"tenantoptions update":                           {{"category", "category"}, {"key", "key"}},
	"tenantoptions updateEdit":                       {{"category", "category"}, {"key", "key"}},
	"remoteaccess configurations get":                {{"device", "device"}, {"id", "id"}},
	"remoteaccess configurations delete":             {{"device", "device"}, {"id", "id"}},
	"remoteaccess configurations update":             {{"device", "device"}, {"id", "id"}},
	"applications deleteApplicationBinary":           {{"application", "application"}, {"binaryId", "binaryId"}},
	"devicegroups children assign":                   {{"id", "id"}, {"childType", "childType"}},
	"devicegroups children create":                   {{"id", "id"}, {"childType", "childType"}},
	"devicegroups children get":                      {{"id", "id"}, {"childType", "childType"}, {"child", "child"}},
	"devicegroups children list":                     {{"id", "id"}, {"childType", "childType"}},
	"devicegroups children unassign":                 {{"id", "id"}, {"childType", "childType"}},
	"devices children assign":                        {{"id", "id"}, {"childType", "childType"}},
	"devices children create":                        {{"id", "id"}, {"childType", "childType"}},
	"devices children get":                           {{"id", "id"}, {"childType", "childType"}, {"child", "child"}},
	"devices children list":                          {{"id", "id"}, {"childType", "childType"}},
	"devices children unassign":                      {{"id", "id"}, {"childType", "childType"}},
	"inventory children assign":                      {{"id", "id"}, {"childType", "childType"}},
	"inventory children unassign":                    {{"id", "id"}, {"childType", "childType"}},
	"agents delete":                                  {{"id", "id"}},
	"agents get":                                     {{"id", "id"}},
	"agents update":                                  {{"id", "id"}},
	"alarms assert count":                            {{"device", "device"}},
	"applications copy":                              {{"id", "id"}},
	"applications createBinary":                      {{"id", "id"}},
	"applications delete":                            {{"id", "id"}},
	"applications get":                               {{"id", "id"}},
	"applications listApplicationBinaries":           {{"id", "id"}},
	"applications update":                            {{"id", "id"}},
	"applications versions create":                   {{"application", "application"}},
	"applications versions delete":                   {{"application", "application"}},
	"applications versions get":                      {{"application", "application"}},
	"applications versions list":                     {{"application", "application"}},
	"applications versions update":                   {{"application", "application"}, {"version", "version"}},
	"configuration delete":                           {{"id", "id"}},
	"configuration get":                              {{"id", "id"}},
	"configuration update":                           {{"id", "id"}},
	"devicegroups assignDevice":                      {{"group", "id"}},
	"devicegroups assignGroup":                       {{"group", "id"}},
	"devicegroups delete":                            {{"id", "id"}},
	"devicegroups get":                               {{"id", "id"}},
	"devicegroups listAssets":                        {{"id", "id"}},
	"devicegroups unassignDevice":                    {{"group", "group"}, {"childDevice", "reference"}},
	"devicegroups unassignGroup":                     {{"id", "id"}, {"child", "child"}},
	"devicegroups update":                            {{"id", "id"}},
	"devicemanagement certificates delete":           {{"id", "id"}},
	"devicemanagement certificates get":              {{"id", "id"}},
	"devicemanagement certificates update":           {{"id", "id"}},
	"deviceprofiles delete":                          {{"id", "id"}},
	"deviceprofiles get":                             {{"id", "id"}},
	"deviceprofiles update":                          {{"id", "id"}},
	"devices assert exists":                          {{"device", "device"}},
	"devices assert fragments":                       {{"device", "device"}},
	"devices assignChild":                            {{"device", "device"}},
	"devices availability get":                       {{"id", "id"}},
	"devices availability set":                       {{"id", "id"}},
	"devices delete":                                 {{"id", "id"}},
	"devices get":                                    {{"id", "id"}},
	"devices getChild":                               {{"device", "device"}, {"reference", "reference"}},
	"devices getSupportedMeasurements":               {{"device", "device"}},
	"devices getSupportedSeries":                     {{"device", "device"}},
	"devices listAssets":                             {{"id", "id"}},
	"devices listChildren":                           {{"device", "device"}},
	"devices services create":                        {{"device", "id"}},
	"devices services delete":                        {{"id", "id"}},
	"devices services get":                           {{"id", "id"}},
	"devices services list":                          {{"device", "device"}},
	"devices services update":                        {{"id", "id"}},
	"devices unassignChild":                          {{"device", "device"}, {"childDevice", "childDevice"}},
	"devices update":                                 {{"id", "id"}},
	"devices user get":                               {{"id", "id"}},
	"devices user update":                            {{"id", "id"}},
	"events assert count":                            {{"device", "device"}},
	"features delete":                                {{"key", "key"}},
	"features get":                                   {{"key", "key"}},
	"features tenants delete":                        {{"key", "key"}, {"tenant", "tenant"}},
	"features tenants disable":                       {{"key", "key"}, {"tenant", "tenant"}},
	"features tenants enable":                        {{"key", "key"}, {"tenant", "tenant"}},
	"features tenants list":                          {{"key", "key"}},
	"features tenants update":                        {{"key", "key"}, {"tenant", "tenant"}},
	"firmware delete":                                {{"id", "id"}},
	"firmware get":                                   {{"id", "id"}},
	"firmware patches create":                        {{"firmware", "firmware"}},
	"firmware patches delete":                        {{"id", "id"}},
	"firmware patches get":                           {{"id", "id"}},
	"firmware update":                                {{"id", "id"}},
	"firmware versions create":                       {{"firmware", "firmware"}},
	"firmware versions delete":                       {{"id", "id"}},
	"firmware versions get":                          {{"id", "id"}},
	"devices statistics list":                        {{"type", "type"}},
	"identity create":                                {{"device", "device"}},
	"identity delete":                                {{"type", "type"}},
	"identity get":                                   {{"type", "type"}},
	"identity list":                                  {{"device", "device"}},
	"inventory assets assign":                        {{"id", "id"}},
	"inventory assets unassign":                      {{"id", "id"}, {"child", "child"}},
	"inventoryroles delete":                          {{"id", "id"}},
	"inventoryroles get":                             {{"id", "id"}},
	"inventoryroles update":                          {{"id", "id"}},
	"measurements assert count":                      {{"device", "device"}},
	"microservices createBinary":                     {{"id", "id"}},
	"microservices delete":                           {{"id", "id"}},
	"microservices disable":                          {{"id", "id"}},
	"microservices get":                              {{"id", "id"}},
	"microservices getBootstrapUser":                 {{"id", "id"}},
	"microservices getStatus":                        {{"id", "id"}},
	"microservices loglevels delete":                 {{"name", "name"}, {"loggerName", "loggerName"}},
	"microservices loglevels get":                    {{"name", "name"}, {"loggerName", "loggerName"}},
	"microservices loglevels list":                   {{"name", "name"}},
	"microservices loglevels set":                    {{"name", "name"}, {"loggerName", "loggerName"}},
	"microservices serviceusers get":                 {{"id", "id"}},
	"microservices update":                           {{"id", "id"}},
	"operations assert count":                        {{"device", "device"}},
	"remoteaccess configurations create-passthrough": {{"device", "device"}},
	"remoteaccess configurations create-telnet":      {{"device", "device"}},
	"remoteaccess configurations create-vnc":         {{"device", "device"}},
	"remoteaccess configurations create-webssh":      {{"device", "device"}},
	"remoteaccess configurations list":               {{"device", "device"}},
	"smartgroups delete":                             {{"id", "id"}},
	"smartgroups get":                                {{"id", "id"}},
	"smartgroups update":                             {{"id", "id"}},
	"software delete":                                {{"id", "id"}},
	"software get":                                   {{"id", "id"}},
	"software update":                                {{"id", "id"}},
	"software versions create":                       {{"software", "software"}},
	"software versions delete":                       {{"id", "id"}},
	"software versions get":                          {{"id", "id"}},
	"tenants applications disable":                   {{"application", "application"}},
	"tenants disableApplication":                     {{"application", "application"}},
	"ui applications plugins delete":                 {{"application", "application"}},
	"ui applications plugins install":                {{"application", "application"}},
	"ui applications plugins replace":                {{"application", "application"}},
	"ui applications plugins update":                 {{"application", "application"}},
	"ui plugins delete":                              {{"id", "id"}},
	"ui plugins get":                                 {{"id", "id"}},
	"ui plugins update":                              {{"id", "id"}},
	"ui plugins versions create":                     {{"plugin", "plugin"}},
	"ui plugins versions delete":                     {{"plugin", "plugin"}},
	"ui plugins versions get":                        {{"plugin", "plugin"}},
	"ui plugins versions list":                       {{"plugin", "plugin"}},
	"ui plugins versions update":                     {{"plugin", "plugin"}, {"version", "version"}},
	"usergroups delete":                              {{"id", "id"}},
	"usergroups get":                                 {{"id", "id"}},
	"usergroups getByName":                           {{"name", "name"}},
	"usergroups update":                              {{"id", "id"}},
	"usergroups roles assign":                        {{"group", "group"}},
	"usergroups roles list":                          {{"group", "group"}},
	"usergroups roles unassign":                      {{"group", "group"}, {"role", "role"}},
	"usergroups users list":                          {{"group", "group"}},
	"users groups assign":                            {{"group", "group"}},
	"users groups unassign":                          {{"group", "group"}, {"user", "user"}},
	"users groups list":                              {{"user", "user"}},
	"users inventoryroles assign":                    {{"user", "user"}},
	"users inventoryroles list":                      {{"user", "user"}},
	"users inventoryroles unassign":                  {{"user", "user"}, {"role", "role"}},
	"users roles assign":                             {{"user", "user"}},
	"users roles list":                               {{"user", "user"}},
	"users roles unassign":                           {{"user", "user"}, {"role", "role"}},
	"userreferences addUserToGroup":                  {{"group", "group"}},
	"userreferences deleteUserFromGroup":             {{"group", "group"}, {"user", "user"}},
	"userreferences listGroupMembership":             {{"id", "id"}},
	"userroles addRoleToGroup":                       {{"group", "group"}},
	"userroles addRoleToUser":                        {{"user", "user"}},
	"userroles deleteRoleFromGroup":                  {{"group", "group"}, {"role", "role"}},
	"userroles deleteRoleFromUser":                   {{"user", "user"}, {"role", "role"}},
	"userroles getRoleReferenceCollectionFromGroup":  {{"group", "group"}},
	"userroles getRoleReferenceCollectionFromUser":   {{"user", "user"}},
	"users delete":                                   {{"id", "id"}},
	"users get":                                      {{"id", "id"}},
	"users listUserMembership":                       {{"id", "id"}},
	"users resetUserPassword":                        {{"id", "id"}},
	"users revokeTOTPSecret":                         {{"id", "id"}},
	"users update":                                   {{"id", "id"}},
}

// userErrorParams are the commands whose missing required value (of the body or
// the query) v2.60.0 reported as a user error (exit code 101).
var userErrorParams = map[string]bool{
	"bulkoperations listOperations":           true,
	"devicegroups children assign":            true,
	"deviceregistration getCredentials":       true,
	"deviceregistration register":             true,
	"deviceregistration register-basic":       true,
	"deviceregistration register-ca":          true,
	"deviceregistration register-external-ca": true,
	"devices children assign":                 true,
	"devices enroll":                          true,
	"inventory additions assign":              true,
	"inventory children assign":               true,
	"inventory findByText":                    true,
}

// inputParams are the path parameters which drive a command whose missing value
// v2.60.0 reported before the path was checked ("Missing required parameter.
// <flag>").
var inputParams = map[string]string{
	"applications deleteApplicationBinary": "binaryId",
	"devicegroups children unassign":       "child",
	"devices children unassign":            "child",
	"inventory additions get":              "id",
	"inventory additions unassign":         "child",
	"inventory assets get":                 "id",
	"inventory children create":            "id",
	"inventory children get":               "id",
	"inventory children list":              "id",
	"inventory children unassign":          "child",
	"systemoptions get":                    "key",
	"tenantoptions delete":                 "key",
	"tenantoptions get":                    "key",
	"tenantoptions update":                 "key",
	"tenantoptions updateEdit":             "key",
}

// commandKey is the command path without the name of the program.
func (r *Runner) commandKey() string {
	_, key, _ := strings.Cut(r.Cmd.CommandPath(), " ")
	return key
}

// missingPathError is the error of the path parameters without a value.
func missingPathError(placeholders ...string) error {
	return cmderrors.CommandError{
		Message:   fmt.Sprintf("missing required parameters. [%s]", strings.Join(placeholders, " ")),
		ErrorType: cmderrors.ErrTypeCommand,
		ExitCode:  cmderrors.ExitError,
	}
}

// errChildType is the error of a missing or unknown --childType (see childref).
var errChildType = cmderrors.CommandError{
	Message:   "invalid value. childType only accepts asset,device,addition",
	ErrorType: cmderrors.ErrTypeCommand,
	ExitCode:  cmderrors.ExitError,
}

// deferMissingParameter handles the error of a required flag without a value.
// For a flag of the path it returns nil: the error is reported per item,
// together with the other path parameters (see missingPathParams). An assert
// command reports it at once, as it is not a failed assertion.
func (r *Runner) deferMissingParameter(name string, err error) error {
	var paramErr *flags.ParameterError
	isMissing := errors.As(err, &paramErr) || strings.HasPrefix(err.Error(), "missing required parameters.")
	if !isMissing || inputParams[r.commandKey()] == name {
		return err
	}
	for _, p := range pathParams[r.commandKey()] {
		if p.flag != name {
			continue
		}
		r.primaryName = name
		return nil
	}
	if userErrorParams[r.commandKey()] {
		return cmderrors.NewUserError(err.Error())
	}
	// another required flag has no value: the path is reported first
	r.primaryName = ""
	if _, pathErr := (&Resolver{r: r, ctx: r.runCtx}).missingPathParams(); pathErr != nil {
		return pathErr
	}
	return err
}

// missingPathParams returns the error of the path parameters without a value
// for the item, or nil.
//
// abort is true when the value is missing for every item: v2.60.0 stopped at the
// first one. An item of the input which has no value itself is a reference
// without a match (exit code 4), and the items after it are used.
func (in *Resolver) missingPathParams() (abort bool, err error) {
	var missing []string
	noMatch := false
	abort = true
	for _, p := range pathParams[in.r.commandKey()] {
		if in.hasValue(p.flag) {
			continue
		}
		fromItem := in.isPrimary(p.flag)
		if fromItem && in.r.driver != nil {
			noMatch = true
			continue
		}
		if fromItem || in.r.flagRefersToInput(p.flag) {
			abort = false
		}
		// the child type is validated (not only required), before the others
		if p.flag == "childType" {
			return abort, errChildType
		}
		missing = append(missing, p.placeholder)
	}
	if len(missing) > 0 {
		return abort, missingPathError(missing...)
	}
	if noMatch {
		return false, cmderrors.ErrNoMatchesFound
	}
	return false, nil
}

// missingWithoutItems returns the error of the path parameters which have no
// value and do not take one from the input, for an input which gave no item (e.g.
// an object without the property of the input). v2.60.0 checked them before it
// read the input.
func (r *Runner) missingWithoutItems() error {
	var missing []string
	for _, p := range pathParams[r.commandKey()] {
		if p.flag == inputParams[r.commandKey()] || r.Cmd.Flags().Lookup(p.flag) == nil {
			continue
		}
		values, err := flags.GetFlagStringValues(r.Cmd, p.flag)
		if err != nil || anyInputReference(values) || strings.Join(values, "") != "" {
			continue
		}
		if p.flag == "childType" {
			return errChildType
		}
		missing = append(missing, p.placeholder)
	}
	if len(missing) > 0 {
		return missingPathError(missing...)
	}
	return nil
}

// isPrimary reports whether the flag takes the item of the input.
func (in *Resolver) isPrimary(name string) bool {
	return name == in.r.primaryName && (!in.r.pipeOverride || in.r.Cmd.Flags().Changed(name))
}

// RefersToInput reports whether the flag reads the piped input, e.g. "--id -".
func (r *Runner) RefersToInput(name string) bool { return r.flagRefersToInput(name) }

// flagRefersToInput reports whether the value of the flag comes from the pipe
// (`-` or `-.path`).
func (r *Runner) flagRefersToInput(name string) bool {
	values, err := flags.GetFlagStringValues(r.Cmd, name)
	return err == nil && anyInputReference(values)
}

// hasValue reports whether the flag has a value for the item. A flag which the
// command does not have counts as given.
func (in *Resolver) hasValue(name string) bool {
	if in.r.Cmd.Flags().Lookup(name) == nil {
		return true
	}
	if in.isPrimary(name) {
		return in.primary != ""
	}
	values, err := flags.GetFlagStringValues(in.r.Cmd, name)
	if err != nil {
		return true
	}
	for _, v := range values {
		if _, ok := iterator.InputReference(v); ok {
			v, _ = in.lookupReference(name, v)
		}
		if v != "" {
			return true
		}
	}
	return false
}
