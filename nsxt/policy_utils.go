// © Broadcom. All Rights Reserved.
// The term "Broadcom" refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: MPL-2.0

package nsxt

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	sdkerrors "github.com/vmware/vsphere-automation-sdk-go/lib/vapi/std/errors"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/bindings"
	"github.com/vmware/vsphere-automation-sdk-go/runtime/protocol/client"
	"github.com/vmware/vsphere-automation-sdk-go/services/nsxt/model"

	realized_state "github.com/vmware/terraform-provider-nsxt/api/infra/realized_state"
	utl "github.com/vmware/terraform-provider-nsxt/api/utl"
	"github.com/vmware/terraform-provider-nsxt/nsxt/util"
)

// ErrNotAPolicyPath - Define an ignorable error for  policy path importer - to indicate that the given path is not a
// policy path and may be processed as an id - which is handy for legacy import method
var ErrNotAPolicyPath = errors.New("specified import identifier is not a policy path")
var ErrUnexpectedPolicyPath = errors.New("unexpected policy path")
var ErrEmptyImportID = errors.New("import identifier cannot be empty")

func isSpaceString(s string) bool {
	return strings.TrimSpace(s) == ""
}

func getOrGenerateID2(d *schema.ResourceData, m interface{}, presenceChecker func(utl.SessionContext, string, client.Connector) (bool, error)) (string, error) {
	connector := getPolicyConnector(m)

	id := d.Get("nsx_id").(string)
	if id == "" {
		return newUUID(), nil
	}
	if !isValidID(id) {
		return "", fmt.Errorf("nsx_id %q is invalid: '/' and '&' characters are not allowed", id)
	}

	exists, err := presenceChecker(getSessionContext(d, m), id, connector)
	if err != nil {
		return "", err
	}

	if exists {
		return "", fmt.Errorf("Resource with id %s already exists", id)
	}

	return id, nil
}

func getOrGenerateID(d *schema.ResourceData, m interface{}, presenceChecker func(string, client.Connector, bool) (bool, error)) (string, error) {
	connector := getPolicyConnector(m)
	isGlobalManager := isPolicyGlobalManager(m)

	id := d.Get("nsx_id").(string)
	if id == "" {
		return newUUID(), nil
	}
	if !isValidID(id) {
		return "", fmt.Errorf("nsx_id %q is invalid: '/' and '&' characters are not allowed", id)
	}

	exists, err := presenceChecker(id, connector, isGlobalManager)
	if err != nil {
		return "", err
	}

	if exists {
		return "", fmt.Errorf("Resource with id %s already exists", id)
	}

	return id, nil
}

func getOrGenerateIDWithParent(d *schema.ResourceData, m interface{}, presenceChecker func(utl.SessionContext, string, string, client.Connector) (bool, error)) (string, error) {
	connector := getPolicyConnector(m)

	id := d.Get("nsx_id").(string)
	if id == "" {
		return newUUID(), nil
	}
	if !isValidID(id) {
		return "", fmt.Errorf("nsx_id %q is invalid: '/' and '&' characters are not allowed", id)
	}

	parentPath := d.Get("parent_path").(string)

	exists, err := presenceChecker(getParentContext(d, m, parentPath), parentPath, id, connector)
	if err != nil {
		return "", err
	}

	if exists {
		return "", fmt.Errorf("Resource with id %s already exists", id)
	}

	return id, nil
}

func newUUID() string {
	uuid, _ := uuid.NewRandom()
	return uuid.String()
}

func getPolicyTagsFromSet(tagSet *schema.Set) []model.Tag {
	tags := tagSet.List()
	var tagList []model.Tag
	for _, tag := range tags {
		data := tag.(map[string]interface{})
		tagScope := data["scope"].(string)
		tagTag := data["tag"].(string)
		elem := model.Tag{
			Scope: &tagScope,
			Tag:   &tagTag}

		tagList = append(tagList, elem)
	}
	return tagList
}

func initPolicyTagsSet(tags []model.Tag) []map[string]interface{} {
	var tagList []map[string]interface{}
	for _, tag := range tags {
		if isManagedDefaultTag(tag) {
			continue
		}
		elem := make(map[string]interface{})
		elem["scope"] = tag.Scope
		elem["tag"] = tag.Tag
		tagList = append(tagList, elem)
	}
	return tagList
}

// initPolicyTagsSetForOutgoingPatch is initPolicyTagsSet without the provider-managed-tag
// filter. GatewayPolicy/SecurityPolicy/VpcGroup's Create and Update seed d's "tag" attribute
// with getPolicyTagsWithProviderManagedDefaults(d, m) immediately before building the NSX
// PATCH payload from schema (via getValidatedTagsFromSchema, which just reads d.Get("tag")) —
// the only way those resources' shared build-and-patch helpers pick up the provider-managed
// tag for the outgoing payload. Using the filtered initPolicyTagsSet here silently strips the
// tag right back out before that read ever happens, so every Update (e.g. a plain description
// change) wipes the tag from the object, only for the next Read's cache-aware tag-check to
// detect it missing and immediately re-patch it. The state actually persisted after Create/
// Update is still correctly filtered regardless, since the CRUD function's own trailing Read
// overwrites "tag" again via setPolicyTagsInSchema (which does filter).
func initPolicyTagsSetForOutgoingPatch(tags []model.Tag) []map[string]interface{} {
	var tagList []map[string]interface{}
	for _, tag := range tags {
		elem := make(map[string]interface{})
		elem["scope"] = tag.Scope
		elem["tag"] = tag.Tag
		tagList = append(tagList, elem)
	}
	return tagList
}

func getIgnoredTagsFromSchema(d *schema.ResourceData) []model.Tag {
	tags, defined := d.GetOk("ignore_tags")
	if !defined {
		return nil
	}

	tagMaps := tags.([]interface{})
	if len(tagMaps) == 0 {
		return nil
	}
	tagMap := tagMaps[0].(map[string]interface{})
	discoveredTags := tagMap["detected"].(*schema.Set)
	return getPolicyTagsFromSet(discoveredTags)
}

func getCustomizedPolicyTagsFromSchema(d *schema.ResourceData, schemaName string) ([]model.Tag, error) {
	tags := d.Get(schemaName).(*schema.Set).List()
	ignoredTags := getIgnoredTagsFromSchema(d)
	tagList := make([]model.Tag, 0)
	seenScopeTag := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		data := tag.(map[string]interface{})
		tagScope := data["scope"].(string)
		tagTag := data["tag"].(string)

		if len(tagScope)+len(tagTag) == 0 {
			return tagList, fmt.Errorf("tag value or scope value needs to be specified")

		}
		elem := model.Tag{
			Scope: &tagScope,
			Tag:   &tagTag}

		tagList = append(tagList, elem)
		seenScopeTag[tagScope+"\x00"+tagTag] = struct{}{}
	}
	// A caller may have already merged ignore_tags into schemaName before calling this
	// function (e.g. config-scoped cache mode stamping provider-managed tags into the
	// schema ahead of building the model). Skip any ignored tag already present above so
	// it isn't sent to NSX twice.
	for _, t := range ignoredTags {
		if t.Scope == nil || t.Tag == nil {
			continue
		}
		if _, dup := seenScopeTag[*t.Scope+"\x00"+*t.Tag]; dup {
			continue
		}
		tagList = append(tagList, t)
	}
	return tagList, nil
}

func setIgnoredTagsInSchema(d *schema.ResourceData, scopesToIgnore []string, tags []map[string]interface{}) {

	elem := make(map[string]interface{})
	elem["scopes"] = scopesToIgnore
	elem["detected"] = tags

	d.Set("ignore_tags", []map[string]interface{}{elem})
}

func getTagScopesToIgnore(d *schema.ResourceData) []string {

	tags, defined := d.GetOk("ignore_tags")
	if !defined {
		return nil
	}
	tagMaps := tags.([]interface{})
	if len(tagMaps) == 0 {
		return nil
	}
	tagMap := tagMaps[0].(map[string]interface{})
	return interface2StringList(tagMap["scopes"].([]interface{}))
}

// TODO - replace with slices.Contains when go is upgraded everywhere
func shouldIgnoreScope(scope string, scopesToIgnore []string) bool {
	for _, scopeToIgnore := range scopesToIgnore {
		if scope == scopeToIgnore {
			return true
		}
	}
	return false
}

// managedDefaultTagScope is the NSX Policy tag scope for provider-injected tracking
// (tag value = provider context_id / tf-run-id) used for Search API scoping and cache.
const managedDefaultTagScope = "nsx-tf/tf-run-id"

func isManagedDefaultTagScope(scope *string) bool {
	if scope == nil {
		return false
	}
	return *scope == managedDefaultTagScope
}

func isManagedDefaultTag(tag model.Tag) bool {
	return isManagedDefaultTagScope(tag.Scope)
}

func getProviderManagedDefaultTags(runID string) []model.Tag {
	if runID == "" {
		return nil
	}
	scope := managedDefaultTagScope
	tagVal := runID
	return []model.Tag{
		{Scope: &scope, Tag: &tagVal},
	}
}

// mergeManagedDefaultAndUserTags ensures:
// - managed default tags are always present (if provided)
// - user tags cannot override managed default tags by scope
func mergeManagedDefaultAndUserTags(managedDefaults []model.Tag, userTags []model.Tag) []model.Tag {
	res := make([]model.Tag, 0, len(managedDefaults)+len(userTags))
	res = append(res, managedDefaults...)

	for _, t := range userTags {
		if isManagedDefaultTag(t) {
			continue
		}
		res = append(res, t)
	}
	return res
}

func getPolicyTagsWithProviderManagedDefaults(d *schema.ResourceData, m interface{}) []model.Tag {
	if !isConfigScopedCacheMode(m) {
		return getPolicyTagsFromSchema(d)
	}
	userTags := getPolicyTagsFromSchema(d)
	runID := m.(nsxtClients).CommonConfig.contextID
	if runID == "" {
		log.Printf("[DEBUG] context_id is empty; skipping provider-managed tag scope %q", managedDefaultTagScope)
	}
	managedDefaults := getProviderManagedDefaultTags(runID)
	return mergeManagedDefaultAndUserTags(managedDefaults, userTags)
}

// getPolicyTagsWithProviderManagedDefaultsValidated is the error-returning counterpart of
// getPolicyTagsWithProviderManagedDefaults, for call sites that validate user-supplied tags
// (e.g. reject an empty scope+tag) and need to propagate that error instead of silently
// dropping it.
func getPolicyTagsWithProviderManagedDefaultsValidated(d *schema.ResourceData, m interface{}) ([]model.Tag, error) {
	userTags, err := getValidatedTagsFromSchema(d)
	if err != nil {
		return nil, err
	}
	if !isConfigScopedCacheMode(m) {
		return userTags, nil
	}
	runID := m.(nsxtClients).CommonConfig.contextID
	if runID == "" {
		log.Printf("[DEBUG] context_id is empty; skipping provider-managed tag scope %q", managedDefaultTagScope)
	}
	managedDefaults := getProviderManagedDefaultTags(runID)
	return mergeManagedDefaultAndUserTags(managedDefaults, userTags), nil
}

func setCustomizedPolicyTagsInSchema(d *schema.ResourceData, tags []model.Tag, schemaName string) {
	var tagList []map[string]interface{}
	var ignoredTagList []map[string]interface{}
	scopesToIgnore := getTagScopesToIgnore(d)
	for _, tag := range tags {
		if isManagedDefaultTag(tag) {
			continue
		}
		elem := make(map[string]interface{})
		elem["scope"] = tag.Scope
		elem["tag"] = tag.Tag
		if tag.Scope != nil && shouldIgnoreScope(*tag.Scope, scopesToIgnore) {
			ignoredTagList = append(ignoredTagList, elem)
		} else {
			tagList = append(tagList, elem)
		}
	}
	err := d.Set(schemaName, tagList)
	if err != nil {
		log.Printf("[WARNING] Failed to set tag in schema: %v", err)
	}

	if len(scopesToIgnore) > 0 {
		setIgnoredTagsInSchema(d, scopesToIgnore, ignoredTagList)
	}
}

func getPolicyTagsFromSchema(d *schema.ResourceData) []model.Tag {
	if d == nil {
		return nil
	}
	// When tag schema is Optional+Computed, d.Get("tag") may still carry tags from prior state
	// even if the user removed the tag block from configuration.
	// In that case, clear user tags but keep any NSX-discovered tags preserved via
	// ignore_tags, so PATCH doesn't silently wipe them out. Return a non-nil empty slice
	// (not nil) when there's nothing to preserve: a nil Tags field is omitted from the
	// PATCH body (leaving NSX's existing tags untouched), while an explicit empty slice
	// tells NSX to clear them -- which is what "no tag block in config" must do for the
	// overwhelming majority of resources that don't use ignore_tags at all.
	if _, ok := d.GetOk("tag"); !ok {
		if ignored := getIgnoredTagsFromSchema(d); len(ignored) > 0 {
			return ignored
		}
		return []model.Tag{}
	}
	tags, _ := getCustomizedPolicyTagsFromSchema(d, "tag")
	return tags
}

func getValidatedTagsFromSchema(d *schema.ResourceData) ([]model.Tag, error) {
	return getCustomizedPolicyTagsFromSchema(d, "tag")
}

func setPolicyTagsInSchema(d *schema.ResourceData, tags []model.Tag) {
	setCustomizedPolicyTagsInSchema(d, tags, "tag")
}

func getPathListFromMap(data map[string]interface{}, attrName string) []string {
	pathList := interface2StringList(data[attrName].(*schema.Set).List())
	if len(pathList) == 0 {
		// Convert empty value to "ANY"
		pathList = append(pathList, "ANY")
	}

	return pathList
}

func setPathListInMap(data map[string]interface{}, attrName string, pathList []string) {
	if len(pathList) == 1 && pathList[0] == "ANY" {
		data[attrName] = nil
	} else {
		data[attrName] = pathList
	}
}

func getPathListFromSchema(d *schema.ResourceData, schemaAttrName string) []string {
	pathList := interface2StringList(d.Get(schemaAttrName).(*schema.Set).List())
	if len(pathList) == 0 {
		// Convert empty value to "ANY"
		pathList = append(pathList, "ANY")
	}
	return pathList
}

func setPathListInSchema(d *schema.ResourceData, attrName string, pathList []string) {
	if len(pathList) == 1 && pathList[0] == "ANY" {
		d.Set(attrName, nil)
		return
	}
	d.Set(attrName, pathList)
}

func getDomainFromResourcePath(rPath string) string {
	return getResourceIDFromResourcePath(rPath, "domains")
}

func getProjectIDFromResourcePath(rPath string) string {
	return getResourceIDFromResourcePath(rPath, "projects")
}

func getResourceIDFromResourcePath(rPath string, rType string) string {
	segments := strings.Split(rPath, "/")
	for i, seg := range segments {
		if seg == rType && i+1 < len(segments) {
			return segments[i+1]
		}
	}
	return ""
}

func parseStandardPolicyPath(path string) ([]string, error) {
	var parents []string
	segments := strings.Split(path, "/")
	if len(segments) < 3 {
		return nil, fmt.Errorf("invalid policy path %s", path)
	}
	if segments[0] != "" {
		return nil, fmt.Errorf("policy path is expected to start with /")
	}
	// starting with *infra index
	idx := 1
	infraPath := true
	if segments[1] == "orgs" {
		if len(segments) < 5 {
			return nil, fmt.Errorf("invalid multitenant policy path %s", path)
		}

		// append org and project
		parents = append(parents, segments[2])
		parents = append(parents, segments[4])
		if len(segments) == 5 { // This is a project path, no further parsing is required
			return parents, nil
		}
		idx = 5

		if len(segments) > 6 && segments[5] == "vpcs" {
			parents = append(parents, segments[6])
			idx = 7
			// vpc paths do not contain infra
			infraPath = false
		}
	}
	if len(segments) < idx {
		return nil, fmt.Errorf("unexpected policy path %s", path)
	}
	if infraPath {
		// continue after infra marker
		if segments[idx] == "infra" || segments[idx] == "global-infra" {
			idx++
		}
	}

	for i, seg := range segments[idx:] {
		// in standard policy path, odd segments are object ids
		if i%2 == 1 {
			parents = append(parents, seg)
		}
	}
	return parents, nil
}

func parseStandardPolicyPathVerifySize(path string, expectedSize int, pathExample string) ([]string, error) {
	parents, err := parseStandardPolicyPath(path)
	if err != nil {
		return parents, err
	}
	if len(parents) != expectedSize {
		return parents, fmt.Errorf("Unexpected parent path %s (expected format %s)", path, pathExample)
	}

	return parents, nil
}

func nsxtDomainResourceImporter(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	importDomain := defaultDomain
	importID := d.Id()
	if isSpaceString(importID) {
		return []*schema.ResourceData{d}, ErrEmptyImportID
	}
	s := strings.Split(importID, "/")
	rd, err := nsxtPolicyPathResourceImporterHelper(d, m)
	if err == nil {
		for i, seg := range s {
			if seg == "domains" {
				d.Set("domain", s[i+1])
			}
		}
		return rd, nil
	} else if !errors.Is(err, ErrNotAPolicyPath) {
		return rd, err
	}
	if len(s) == 2 {
		importDomain = s[0]
		d.SetId(s[1])
	} else {
		d.SetId(s[0])
	}

	d.Set("domain", importDomain)

	return []*schema.ResourceData{d}, nil
}

func getParameterFromPolicyPath(startDelimiter, endDelimiter, policyPath string) (string, error) {
	startIndex := strings.Index(policyPath, startDelimiter)
	endIndex := strings.Index(policyPath, endDelimiter)
	if startIndex < 0 || endIndex < 0 || (startIndex+len(startDelimiter)) > endIndex {
		return "", fmt.Errorf("failed to parse policy path %s, delimited by '%s' and '%s'", policyPath, startDelimiter, endDelimiter)
	}
	return policyPath[startIndex+len(startDelimiter) : endIndex], nil
}

func validateImportPolicyPath(policyPath string) error {
	if isSpaceString(policyPath) {
		return ErrEmptyImportID
	}
	_, err := url.ParseRequestURI(policyPath)
	if err != nil {
		return ErrNotAPolicyPath
	}
	if strings.Contains(policyPath, "//") {
		return ErrNotAPolicyPath
	}
	if !isPolicyPath(policyPath) {
		return ErrNotAPolicyPath
	}
	return nil
}

func isValidResourceID(id string) bool {
	if isSpaceString(id) {
		return false
	}
	if len(id) > 1024 {
		return false
	}
	if strings.Contains(id, "/") {
		return false
	}
	return true
}

func nsxtVersionCheckImporter(minVersion string, resource string, handler schema.StateFunc) schema.StateFunc {
	// Check NSX version compatibility for import
	return func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
		// Check NSX version compatibility for import
		if !util.NsxVersionHigherOrEqual(minVersion) {
			return []*schema.ResourceData{d}, fmt.Errorf("%s resource import requires NSX version %s or higher", resource, minVersion)
		}
		return handler(d, m)
	}
}

// This importer function accepts policy path only as import ID
func getPolicyPathResourceImporter(pathExample string) func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	return func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
		rd, err := nsxtPolicyPathResourceImporterHelper(d, m)
		if errors.Is(err, ErrNotAPolicyPath) || errors.Is(err, ErrUnexpectedPolicyPath) {
			return rd, fmt.Errorf("Invalid policy path %s; expected format: %s", d.Id(), pathExample)
		} else if err != nil {
			return rd, err
		}
		return rd, nil
	}
}

func getMultitenancyPathExample(pathExample string) string {
	return fmt.Sprintf("%s or /orgs/[org]/projects/[project]%s", pathExample, pathExample)
}

// This importer function accepts policy path or resource ID
func getPolicyPathOrIDResourceImporter(pathExample string) func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	return func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
		rd, err := nsxtPolicyPathResourceImporterHelper(d, m)
		if errors.Is(err, ErrUnexpectedPolicyPath) {
			return rd, fmt.Errorf("Invalid policy path %s; expected format: %s", d.Id(), pathExample)
		}
		if errors.Is(err, ErrNotAPolicyPath) {
			if !isValidResourceID(d.Id()) {
				return rd, fmt.Errorf("Invalid policy path or id %s; when importing with path, expected format is %s", d.Id(), pathExample)
			}
			return rd, nil
		} else if err != nil {
			return rd, err
		}
		return rd, nil
	}
}

// policyPathMatchesExample returns true if the policy path has the same structure as the example.
// Segments of the example in square brackets are placeholders, which should be non-empty in the path.
// All other segments, such as the resource collection, must be identical.
func policyPathMatchesExample(path, example string) bool {
	pathSegs := strings.Split(path, "/")
	exampleSegs := strings.Split(example, "/")
	if len(pathSegs) != len(exampleSegs) {
		return false
	}
	for i, exampleSeg := range exampleSegs {
		if strings.HasPrefix(exampleSeg, "[") && strings.HasSuffix(exampleSeg, "]") {
			if isSpaceString(pathSegs[i]) {
				return false
			}
			continue
		}
		if pathSegs[i] != exampleSeg {
			return false
		}
	}
	return true
}

// This importer function accepts VPC path only
func getVpcPathResourceImporter(pathExample string) func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	return func(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
		// Verify the path structure and collection before the importer helper changes the resource data
		if !policyPathMatchesExample(d.Id(), pathExample) {
			if err := validateImportPolicyPath(d.Id()); errors.Is(err, ErrEmptyImportID) {
				return []*schema.ResourceData{d}, err
			}
			return []*schema.ResourceData{d}, fmt.Errorf("Invalid policy path %s; expected format: %s", d.Id(), pathExample)
		}

		rd, err := nsxtPolicyPathResourceImporterHelper(d, m)
		if errors.Is(err, ErrNotAPolicyPath) || errors.Is(err, ErrUnexpectedPolicyPath) {
			return rd, fmt.Errorf("Invalid policy path %s; expected format: %s", d.Id(), pathExample)
		}

		if err != nil {
			return rd, err
		}

		// verify that both project and vpc were set in schema by the importer helper above
		projectID, vpcID, _ := getContextDataFromSchema(d)
		if projectID == "" || vpcID == "" {
			return rd, fmt.Errorf("imported resource policy path should have both project_id and vpc_id fields")
		}
		return rd, nil
	}
}

func nsxtPolicyPathResourceImporterHelper(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	importID := d.Id()
	err := validateImportPolicyPath(importID)
	if err != nil {
		return []*schema.ResourceData{d}, err
	}

	pathSegs := strings.Split(importID, "/")
	if len(pathSegs) < 2 {
		return nil, fmt.Errorf("invalid policy path %s", importID)
	}
	if strings.Contains(pathSegs[1], "infra") {
		// not multitenancy based path
		d.SetId(pathSegs[len(pathSegs)-1])
	} else if len(pathSegs) < 5 {
		return nil, fmt.Errorf("invalid policy multitenancy path %s", importID)
	} else if pathSegs[1] == "orgs" && pathSegs[3] == "projects" {
		// pathSegs[2] should contain the organization. Once we support multiple organization, it should be
		// assigned into the context as well
		ctxMap := make(map[string]interface{})
		ctxMap["project_id"] = pathSegs[4]
		if len(pathSegs) > 6 && pathSegs[5] == "vpcs" {
			ctxMap["vpc_id"] = pathSegs[6]
		}
		d.Set("context", []interface{}{ctxMap})
		d.SetId(pathSegs[len(pathSegs)-1])
	} else {
		return nil, fmt.Errorf("invalid policy multitenancy path %s", importID)
	}
	return []*schema.ResourceData{d}, nil
}

func nsxtParentPathResourceImporter(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	importID := d.Id()
	err := validateImportPolicyPath(importID)
	if err != nil {
		return []*schema.ResourceData{}, err
	}

	pathSegs := strings.Split(importID, "/")
	segCount := len(pathSegs)
	d.SetId(pathSegs[segCount-1])
	// to get parent path size, remove last two tokens (id and separator) plus two slashes
	truncateSize := len(pathSegs[segCount-1]) + len(pathSegs[segCount-2]) + 2
	d.Set("parent_path", importID[:len(importID)-truncateSize])
	return []*schema.ResourceData{d}, nil
}

// nsxtTGWRoutingChildResourceImporter handles import for Transit Gateway child
// resources that NSX nests under an intermediate "routing" singleton (prefix
// lists, route maps, community lists, BFD peers), e.g.
// .../transit-gateways/[tgw]/routing/prefix-lists/[id]. That singleton has no
// corresponding schema attribute, so parent_path must resolve to the Transit
// Gateway path itself, matching what users supply in config.
func nsxtTGWRoutingChildResourceImporter(d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	rd, err := nsxtParentPathResourceImporter(d, m)
	if err != nil {
		return rd, err
	}
	parentPath := rd[0].Get("parent_path").(string)
	rd[0].Set("parent_path", strings.TrimSuffix(parentPath, "/routing"))
	return rd, nil
}

func isPolicyPath(policyPath string) bool {
	pathSegs := strings.Split(policyPath, "/")
	if len(pathSegs) < 4 {
		return false
	} else if pathSegs[0] != "" || pathSegs[len(pathSegs)-1] == "" {
		return false
	} else if pathSegs[1] == "discovered-sites" {
		return len(pathSegs) >= 6 && pathSegs[2] != "" && pathSegs[3] == "infra" && pathSegs[4] != ""
	} else if !strings.Contains(pathSegs[1], "infra") && pathSegs[1] != "orgs" {
		return false
	}
	return true
}

func isValidID(id string) bool {
	return !strings.ContainsAny(id, "/&")
}

// validateNsxID returns an error if id is non-empty and contains characters
// that are illegal in NSX-T resource identifiers.
func validateNsxID(id string) error {
	if id != "" && !isValidID(id) {
		return fmt.Errorf("nsx_id %q is invalid: '/' and '&' characters are not allowed", id)
	}
	return nil
}

// getNsxIDFromSchema reads nsx_id from the resource schema, validates it, and
// returns a generated UUID when no id was supplied. Returns an error if the
// supplied id contains characters that are illegal in NSX-T resource identifiers.
func getNsxIDFromSchema(d *schema.ResourceData) (string, error) {
	id := d.Get("nsx_id").(string)
	if err := validateNsxID(id); err != nil {
		return "", err
	}
	if id == "" {
		return newUUID(), nil
	}
	return id, nil
}

func getPolicyIDFromPath(path string) string {
	tokens := strings.Split(path, "/")
	return tokens[len(tokens)-1]
}

func interfaceListToStringList(interfaces []interface{}) []string {
	var strList []string
	for _, elem := range interfaces {
		strList = append(strList, elem.(string))
	}
	return strList
}

// stringListsEqualIgnoreOrder reports whether two slices contain the same strings
// with the same multiplicity. NSX may return tier-0 (and similar) path lists in
// a canonical order that does not match the configuration order.
func stringListsEqualIgnoreOrder(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	ac := append([]string(nil), a...)
	bc := append([]string(nil), b...)
	sort.Strings(ac)
	sort.Strings(bc)
	for i := range ac {
		if ac[i] != bc[i] {
			return false
		}
	}
	return true
}

// diffSuppressStringListOfPathsOrder returns a DiffSuppressFunc for a TypeList of
// policy path strings when the remote API may reorder elements. The SDK invokes
// the suppressor for each diff key (attr.0, attr.1, …); we compare the full lists.
func diffSuppressStringListOfPathsOrder(attr string) schema.SchemaDiffSuppressFunc {
	prefix := attr + "."
	return func(k, old, new string, d *schema.ResourceData) bool {
		if !strings.HasPrefix(k, prefix) {
			return false
		}
		if strings.HasSuffix(k, ".#") {
			return false
		}
		o, n := d.GetChange(attr)
		oldList, _ := o.([]interface{})
		newList, _ := n.([]interface{})
		if oldList == nil {
			oldList = []interface{}{}
		}
		if newList == nil {
			newList = []interface{}{}
		}
		return stringListsEqualIgnoreOrder(interfaceListToStringList(oldList), interfaceListToStringList(newList))
	}
}

func policyResourceNotSupportedError() error {
	return fmt.Errorf("This NSX policy resource is not supported with given provider settings")
}

func collectSeparatedStringListToMap(stringList []string, separator string) map[string]string {
	strMap := make(map[string]string)
	for _, elem := range stringList {
		segs := strings.Split(elem, separator)
		if len(segs) > 1 {
			strMap[segs[0]] = segs[1]
		}

	}
	return strMap
}

func stringListToCommaSeparatedString(stringList []string) *string {
	if len(stringList) > 0 {
		var str string
		for i, seg := range stringList {
			str += seg
			if i < len(stringList)-1 {
				str += ","
			}
		}
		return &str
	}
	return nil
}

func commaSeparatedStringToStringList(commaString string) []string {
	var strList []string
	for _, seg := range strings.Split(commaString, ",") {
		if seg != "" {
			strList = append(strList, seg)
		}
	}
	return strList
}

var cliRealizedEntitiesClient = realized_state.NewRealizedEntitiesClient

func nsxtPolicyWaitForRealizationStateConf(connector client.Connector, d *schema.ResourceData, m interface{}, realizedEntityPath string, timeout int) *resource.StateChangeConf {
	sessionContext := getSessionContext(d, m)
	client := cliRealizedEntitiesClient(sessionContext, connector)
	pendingStates := []string{"UNKNOWN", "UNREALIZED"}
	targetStates := []string{"REALIZED", "ERROR"}
	stateConf := &resource.StateChangeConf{
		Pending: pendingStates,
		Target:  targetStates,
		Refresh: func() (interface{}, string, error) {

			realizationResult, realizationError := client.List(realizedEntityPath, nil)
			if realizationError == nil {
				// Find the right entry
				for _, objInList := range realizationResult.Results {
					if objInList.State != nil {
						return objInList, *objInList.State, nil
					}
				}
				// Realization info not found yet
				return nil, "UNKNOWN", nil
			}
			return nil, "", realizationError
		},
		Timeout:    time.Duration(timeout) * time.Second,
		MinTimeout: 1 * time.Second,
		Delay:      1 * time.Second,
	}

	return stateConf
}

func getPolicyEnforcementPointPath(m interface{}) string {
	return "/infra/sites/default/enforcement-points/" + getPolicyEnforcementPoint(m)
}

func getGlobalPolicyEnforcementPointPathWithLocation(m interface{}, location string) string {
	return "/global-infra/sites/" + location + "/enforcement-points/" + getPolicyEnforcementPoint(m)
}

func convertModelBindingType(obj interface{}, sourceType bindings.BindingType, destType bindings.BindingType) (interface{}, error) {
	converter := bindings.NewTypeConverter()
	dataValue, err := converter.ConvertToVapi(obj, sourceType)
	if err != nil {
		return nil, err[0]
	}

	gmObj, err := converter.ConvertToGolang(dataValue, destType)
	if err != nil {
		return nil, err[0]
	}

	return gmObj, nil
}

func retryUponPreconditionFailed(readAndUpdate func() error, maxRetryAttempts int) error {
	// This retry specific to Precondition Error, and solution
	// here required refreshing the object, and updating revision
	// in request body. This can not be solved with SDK-based retry
	// functionality since it always retries with same request.
	var err error
	for i := 0; i <= maxRetryAttempts; i++ {
		err = readAndUpdate()
		if err == nil {
			return nil
		}

		if _, ok := err.(sdkerrors.InvalidRequest); !ok {
			// other type of error
			return err
		}

		log.Printf("[INFO] Refreshing object and repeating operation, attempt %d", i+1)
	}

	return err
}

func getElemOrEmptyMapFromSchema(d *schema.ResourceData, key string) map[string]interface{} {
	e := d.Get(key)
	if e != nil {
		elems := e.([]interface{})
		if len(elems) > 0 {
			if elemMap, ok := elems[0].(map[string]interface{}); ok {
				return elemMap
			}
		}
	}
	return make(map[string]interface{})
}

func getElemOrEmptyMapFromMap(d map[string]interface{}, key string) map[string]interface{} {
	e := d[key]
	if e != nil {
		elems := e.([]interface{})
		if len(elems) > 0 {
			if elemMap, ok := elems[0].(map[string]interface{}); ok {
				return elemMap
			}
		}
	}
	return make(map[string]interface{})
}

func setPolicyLbHTTPHeaderInSchema(d *schema.ResourceData, attrName string, headers []model.LbHttpRequestHeader) {
	var headerList []map[string]string
	for _, header := range headers {
		if header.HeaderName == nil || header.HeaderValue == nil {
			log.Printf("[WARNING] LB HTTP header entry has nil HeaderName or HeaderValue, skipping")
			continue
		}
		elem := make(map[string]string)
		elem["name"] = *header.HeaderName
		elem["value"] = *header.HeaderValue
		headerList = append(headerList, elem)
	}
	d.Set(attrName, headerList)
}

func getPolicyLbHTTPHeaderFromSchema(d *schema.ResourceData, attrName string) []model.LbHttpRequestHeader {
	headers := d.Get(attrName).(*schema.Set).List()
	var headerList []model.LbHttpRequestHeader
	for _, header := range headers {
		data := header.(map[string]interface{})
		name := data["name"].(string)
		value := data["value"].(string)
		elem := model.LbHttpRequestHeader{
			HeaderName:  &name,
			HeaderValue: &value}

		headerList = append(headerList, elem)
	}
	return headerList
}

func getPolicyLbMonitorPortSchema() *schema.Schema {
	return &schema.Schema{
		Type:         schema.TypeInt,
		Description:  "If the monitor port is specified, it would override pool member port setting for healthcheck. A port range is not supported",
		Optional:     true,
		ValidateFunc: validation.IntBetween(1, 65535),
	}
}

func getPolicyLbMonitorPortFromSchema(d *schema.ResourceData) *int64 {
	value, set := d.GetOk("monitor_port")
	if !set {
		return nil
	}
	monitorPort := int64(value.(int))
	return &monitorPort
}

func getVpcParentsFromContext(context utl.SessionContext) []string {
	return []string{utl.DefaultOrgID, context.ProjectID, context.VPCID}
}

func getPolicyKeyValuePairListFromSchema(kvIList interface{}) []model.KeyValuePair {
	var kvList []model.KeyValuePair
	if kvIList != nil {
		for _, kv := range kvIList.([]interface{}) {
			kvMap := kv.(map[string]interface{})
			key := kvMap["key"].(string)
			val := kvMap["value"].(string)
			kvList = append(kvList, model.KeyValuePair{Key: &key, Value: &val})
		}
	}
	return kvList
}

func setPolicyKeyValueListForSchema(kvList []model.KeyValuePair) interface{} {
	var kvIList []interface{}
	for _, ec := range kvList {
		kvMap := make(map[string]interface{})
		kvMap["key"] = ec.Key
		kvMap["value"] = ec.Value
		kvIList = append(kvIList, kvMap)
	}
	return kvIList
}

// Helper functions for safe string/int64 value extraction
func getStringValue(ptr *string) string {
	if ptr == nil {
		return ""
	}
	return *ptr
}

func getInt64Value(ptr *int64) int64 {
	if ptr == nil {
		return 0
	}
	return *ptr
}
