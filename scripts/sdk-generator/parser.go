package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	ir "github.com/openshift-online/hypershell/scripts/openapi-ir"
)

// standardListParameters are the pagination/search/order/fields query
// parameters already modeled by the shared ListOptions type and query-string
// builder. Any other list query parameter is projected as an extra option.
var standardListParameters = map[string]bool{
	"page": true, "size": true, "search": true, "orderBy": true, "fields": true,
}

// listEnvelopeFields are the properties contributed by the shared list envelope
// (ListMeta plus ObjectReference) and the items array. Any other property on a
// list response schema is projected as an extra list field.
var listEnvelopeFields = map[string]bool{
	"kind": true, "page": true, "size": true, "total": true,
	"id": true, "href": true, "created_at": true, "updated_at": true,
	"items": true,
}

func parseSpec(specPath, apiPrefix string) (*Spec, error) {
	document, err := ir.Load(specPath, ir.LoadOptions{})
	if err != nil {
		return nil, fmt.Errorf("load canonical OpenAPI IR: %w", err)
	}
	if err := document.ValidateProjectionNames(); err != nil {
		return nil, fmt.Errorf("validate SDK projection: %w", err)
	}

	resourceViews := primaryCollectionViews(document, apiPrefix)
	resources := make([]Resource, 0, len(resourceViews))
	for _, view := range resourceViews {
		schema := document.Schema(view.SchemaRef)
		if schema == nil || schema.Name == "" {
			continue
		}
		if schema.Name == "ObjectReference" {
			continue
		}
		resource, err := projectResource(document, schema, view)
		if err != nil {
			return nil, fmt.Errorf("project resource %s: %w", schema.Name, err)
		}
		resources = append(resources, resource)
	}
	for _, view := range scopedCollectionViews(document, apiPrefix) {
		resource, err := projectScopedResource(document, view)
		if err != nil {
			return nil, fmt.Errorf("project scoped resource %s: %w", view.Path, err)
		}
		resources = append(resources, resource)
	}
	sort.Slice(resources, func(i, j int) bool { return resources[i].Name < resources[j].Name })
	return &Spec{
		Resources:           resources,
		APIPrefix:           apiPrefix,
		ExtraListParameters: collectExtraListParameters(document, apiPrefix),
	}, nil
}

// collectExtraListParameters returns the deduped, name-sorted union of
// non-standard query parameters declared on primary (unscoped) list collection
// operations. These are projected onto the shared ListOptions type so custom
// list filters (for example an ownership filter) are generated rather than
// hand-added. Scoped collections carry their list parameters on their own
// per-resource ListOptions type (see Resource.ListParameters) and are excluded
// here so the shared type is not polluted with scope-specific filters.
// A parameter restricted to an enum is excluded for the same reason: its value
// set belongs to one resource (a status or a sort field list), so it cannot be
// typed on the option type that every resource shares.
func collectExtraListParameters(document *ir.Document, apiPrefix string) []Field {
	views := primaryCollectionViews(document, apiPrefix)
	seen := make(map[string]bool)
	var extra []Field
	for _, view := range views {
		listOperation := operationAt(document, view.Path, "GET")
		if listOperation == nil {
			continue
		}
		for _, parameter := range listOperation.Parameters {
			if parameter.In != "query" || parameter.Schema == nil {
				continue
			}
			if standardListParameters[parameter.Name] || seen[parameter.Name] {
				continue
			}
			if schema := document.Schema(parameter.Schema.Ref); schema != nil && len(schema.Enum) > 0 {
				continue
			}
			seen[parameter.Name] = true
			openAPIType, format, goType, tsType, modelRef := projectedTypes(document, parameter.Schema, parameter.Required, false)
			extra = append(extra, Field{
				Name: parameter.Name, GoName: toGoName(parameter.Name), TSName: toCamelCase(parameter.Name),
				Type: openAPIType, Format: format, GoType: goType, TSType: tsType,
				Required: parameter.Required, ModelRef: modelRef,
			})
		}
	}
	sort.Slice(extra, func(i, j int) bool { return extra[i].Name < extra[j].Name })
	return extra
}

// listExtraFields returns the properties of a list response schema that fall
// outside the shared list envelope and the items array, projected for SDK
// output. The result is sorted by property name for deterministic generation.
func listExtraFields(document *ir.Document, listType string) []Field {
	if listType == "" {
		return nil
	}
	listSchema := document.Schema(listType)
	if listSchema == nil {
		return nil
	}
	properties := document.EffectiveProperties(listSchema.Ref)
	names := make([]string, 0, len(properties))
	for name := range properties {
		if listEnvelopeFields[name] {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	fields := make([]Field, 0, len(names))
	for _, name := range names {
		property := properties[name]
		openAPIType, format, goType, tsType, modelRef := projectedTypes(document, property.Schema, property.Required, property.Nullable)
		fields = append(fields, Field{
			Name: name, GoName: toGoName(name), PythonName: name, TSName: toCamelCase(name),
			Type: openAPIType, Format: format, GoType: goType, PythonType: toPythonType(openAPIType, format), TSType: tsType,
			Required: property.Required, ReadOnly: property.ReadOnly, Nullable: property.Nullable,
			Sensitive: extensionIsTrue(property.Extensions, "x-sensitive"), ModelRef: modelRef,
			JSONTag: jsonTag(name, property.Required),
		})
	}
	return fields
}

func projectScopedResource(document *ir.Document, collection *ir.ResourceView) (Resource, error) {
	listOperation := operationAt(document, collection.Path, "GET")
	createOperation := operationAt(document, collection.Path, "POST")
	if listOperation == nil || createOperation == nil {
		return Resource{}, fmt.Errorf("scoped collection requires GET and POST operations")
	}

	listType := successSchemaName(document, listOperation, "200")
	createRequestType := requestSchemaName(document, createOperation)
	createResponseType := successSchemaName(document, createOperation, "201")
	if listType == "" || createRequestType == "" || createResponseType == "" {
		return Resource{}, fmt.Errorf("scoped collection requires named list, create request, and create response schemas")
	}
	itemType := listItemSchemaName(document, listType)
	if itemType == "" {
		return Resource{}, fmt.Errorf("list schema %s has no named items schema", listType)
	}

	// The item path is <collection>/{param}; it may support GET, PATCH, and/or
	// DELETE. GET is optional (e.g. the access facade has PATCH+DELETE, no GET).
	itemPrefix := strings.TrimSuffix(collection.Path, "/") + "/"
	itemPath := ""
	for _, operation := range document.Operations {
		if !strings.HasPrefix(operation.Path, itemPrefix) {
			continue
		}
		remainder := strings.TrimPrefix(operation.Path, itemPrefix)
		if strings.Contains(remainder, "/") || !strings.HasPrefix(remainder, "{") {
			continue
		}
		itemPath = operation.Path
		break
	}
	if itemPath == "" {
		return Resource{}, fmt.Errorf("scoped collection %s has no item operation", collection.Path)
	}

	getResponseType := ""
	if getOperation := operationAt(document, itemPath, "GET"); getOperation != nil {
		getResponseType = successSchemaName(document, getOperation, "200")
		if getResponseType == "" {
			return Resource{}, fmt.Errorf("item GET requires a named response schema")
		}
	}

	patchRequestType := ""
	patchResponseType := ""
	if patchOperation := operationAt(document, itemPath, "PATCH"); patchOperation != nil {
		patchRequestType = requestSchemaName(document, patchOperation)
		patchResponseType = successSchemaName(document, patchOperation, "200")
		if patchRequestType == "" || patchResponseType == "" {
			return Resource{}, fmt.Errorf("item PATCH requires named request and response schemas")
		}
	}

	// Optional in-place role action: an item "<item>/role" POST with a named
	// request schema. The response reuses the item schema with 200/202.
	roleUpdateRequestType := ""
	if roleOperation := operationAt(document, itemPath+"/role", "POST"); roleOperation != nil {
		roleUpdateRequestType = requestSchemaName(document, roleOperation)
		if roleUpdateRequestType == "" {
			return Resource{}, fmt.Errorf("item role action requires a named request schema")
		}
	}

	// Optional directory sub-collection search: a "<collection>/directory" GET.
	directoryPath := strings.TrimSuffix(collection.Path, "/") + "/directory"
	directoryListType := ""
	if directoryOperation := operationAt(document, directoryPath, "GET"); directoryOperation != nil {
		directoryListType = successSchemaName(document, directoryOperation, "200")
	}

	name := strings.TrimSuffix(itemType, "ListItem")
	if name == itemType {
		name = itemType
	}

	scopeParameters := make([]PathParameter, 0, len(collection.ScopeParameters))
	for _, parameter := range collection.ScopeParameters {
		scopeParameters = append(scopeParameters, newPathParameter(parameter))
	}
	itemParameterName := lastPathParameter(itemPath)
	itemParameter := newPathParameter(itemParameterName)

	roots := []string{listType, itemType, createRequestType, createResponseType, getResponseType, patchRequestType, patchResponseType, roleUpdateRequestType, directoryListType}
	models := projectModels(document, roots)
	listParameters := make([]Field, 0)
	for _, parameter := range listOperation.Parameters {
		if parameter.In != "query" || parameter.Schema == nil {
			continue
		}
		openAPIType, format, goType, tsType, modelRef := projectedTypes(document, parameter.Schema, parameter.Required, false)
		listParameters = append(listParameters, Field{
			Name: parameter.Name, GoName: toGoName(parameter.Name), TSName: toCamelCase(parameter.Name),
			Type: openAPIType, Format: format, GoType: goType, TSType: tsType,
			Required: parameter.Required, ModelRef: modelRef,
		})
	}

	hasGet := getResponseType != ""
	hasRevoke := operationAt(document, itemPath+"/revoke", "POST") != nil
	hasPatch := patchRequestType != ""
	hasDirectorySearch := directoryListType != ""

	// Ordered, deduped type names the TS scoped client imports. The order
	// preserves the historical layout so unchanged resources regenerate
	// byte-identically.
	tsImports := dedupeStrings([]string{
		createRequestType,
		createResponseType,
		optional(hasGet, getResponseType),
		itemType,
		listType,
		optional(roleUpdateRequestType != "", roleUpdateRequestType),
		optional(hasPatch, patchRequestType),
		optional(hasPatch, patchResponseType),
		optional(hasDirectorySearch, directoryListType),
		name + "ListOptions",
	})

	resource := Resource{
		Name:                  name,
		Plural:                resourcePlural(name),
		PathSegment:           lastLiteralSegment(collection.Path),
		Scoped:                true,
		ScopeParameters:       scopeParameters,
		ItemParameter:         &itemParameter,
		GoCollectionPath:      goPathExpression(collection.Path, scopeParameters, nil),
		GoItemPath:            goPathExpression(itemPath, scopeParameters, &itemParameter),
		TSCollectionPath:      tsPathExpression(collection.Path, scopeParameters, nil),
		TSItemPath:            tsPathExpression(itemPath, scopeParameters, &itemParameter),
		ListType:              listType,
		ItemType:              itemType,
		CreateRequestType:     createRequestType,
		CreateResponseType:    createResponseType,
		GetResponseType:       getResponseType,
		Models:                models,
		ListParameters:        listParameters,
		ListExtraFields:       listExtraFields(document, listType),
		HasDelete:             operationAt(document, itemPath, "DELETE") != nil,
		HasGet:                hasGet,
		HasRevoke:             hasRevoke,
		HasRoleUpdate:         roleUpdateRequestType != "",
		RoleUpdateRequestType: roleUpdateRequestType,
		HasPatch:              hasPatch,
		PatchRequestType:      patchRequestType,
		PatchResponseType:     patchResponseType,
		HasDirectorySearch:    hasDirectorySearch,
		DirectoryListType:     directoryListType,
		TSImports:             tsImports,
	}
	if hasDirectorySearch {
		resource.GoDirectoryPath = goPathExpression(directoryPath, scopeParameters, nil)
		resource.TSDirectoryPath = tsPathExpression(directoryPath, scopeParameters, nil)
	}
	if hasRevoke {
		resource.Actions = []string{"revoke"}
	}
	if roleUpdateRequestType != "" {
		resource.Actions = append(resource.Actions, "role")
		sort.Strings(resource.Actions)
	}
	return resource, nil
}

func optional(include bool, value string) string {
	if include {
		return value
	}
	return ""
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func scopedCollectionViews(document *ir.Document, apiPrefix string) []*ir.ResourceView {
	var result []*ir.ResourceView
	seen := make(map[string]bool)
	for _, view := range document.ResourceViews {
		if view.Kind != ir.ResourceCollection || !view.Capabilities.Has(ir.CapabilityList) || len(view.ScopeParameters) == 0 {
			continue
		}
		remainder := strings.TrimPrefix(view.Path, strings.TrimSuffix(apiPrefix, "/")+"/")
		if remainder == view.Path || remainder == "" || !strings.Contains(remainder, "/") || seen[view.Path] {
			continue
		}
		// A nested collection that cannot be POSTed to (e.g. a ".../directory"
		// search sub-collection) is not a resource in its own right; it is
		// projected as a method on its parent resource instead.
		if operationAt(document, view.Path, "POST") == nil {
			continue
		}
		// HyperShell local adjustment: the scoped templates page through a
		// list with page, size, and total. A nested collection whose list is
		// not paged (for example the owners of a platform service account) is
		// not projected as a scoped resource.
		if !pagedList(document, successSchemaName(document, operationAt(document, view.Path, "GET"), "200")) {
			continue
		}
		seen[view.Path] = true
		result = append(result, view)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result
}

// pagedList reports whether the named list schema carries the paging total
// that the scoped list templates read.
func pagedList(document *ir.Document, listType string) bool {
	listSchema := document.Schema(listType)
	if listSchema == nil {
		return false
	}
	return document.EffectiveProperties(listSchema.Ref)["total"] != nil
}

func operationAt(document *ir.Document, path, method string) *ir.Operation {
	for _, operation := range document.Operations {
		if operation.Path == path && operation.Method == method {
			return operation
		}
	}
	return nil
}

func successSchemaName(document *ir.Document, operation *ir.Operation, preferredStatus string) string {
	if operation == nil {
		return ""
	}
	for pass := 0; pass < 2; pass++ {
		for _, response := range operation.Responses {
			if pass == 0 && response.Status != preferredStatus {
				continue
			}
			if pass == 1 && !strings.HasPrefix(response.Status, "2") {
				continue
			}
			for _, content := range response.Content {
				if content.Schema != nil {
					if schema := document.Schema(content.Schema.Ref); schema != nil {
						return schema.Name
					}
				}
			}
		}
	}
	return ""
}

func requestSchemaName(document *ir.Document, operation *ir.Operation) string {
	if operation == nil || operation.RequestBody == nil {
		return ""
	}
	for _, content := range operation.RequestBody.Content {
		if content.Schema != nil {
			if schema := document.Schema(content.Schema.Ref); schema != nil {
				return schema.Name
			}
		}
	}
	return ""
}

func listItemSchemaName(document *ir.Document, listType string) string {
	listSchema := document.Schema(listType)
	if listSchema == nil {
		return ""
	}
	items := document.EffectiveProperties(listSchema.Ref)["items"]
	if items == nil || items.Schema == nil {
		return ""
	}
	arraySchema := document.Schema(items.Schema.Ref)
	if arraySchema == nil || arraySchema.Items == nil {
		return ""
	}
	itemSchema := document.Schema(arraySchema.Items.Ref)
	if itemSchema == nil {
		return ""
	}
	return itemSchema.Name
}

func projectModels(document *ir.Document, roots []string) []Model {
	seen := make(map[string]bool)
	var visit func(string)
	visit = func(name string) {
		schema := document.Schema(name)
		if schema == nil || schema.Name == "" || seen[schema.Name] || schema.Name == "ObjectReference" || schema.Name == "Error" {
			return
		}
		seen[schema.Name] = true
		for _, composed := range schema.AllOf {
			if child := document.Schema(composed.Ref); child != nil {
				visit(child.Name)
			}
		}
		for _, property := range document.EffectiveProperties(schema.Ref) {
			visitSchemaReference(document, property.Schema, visit)
		}
		visitSchemaReference(document, schema.Items, visit)
	}
	for _, root := range roots {
		visit(root)
	}

	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	models := make([]Model, 0, len(names))
	for _, name := range names {
		schema := document.Schema(name)
		openAPIType, _ := schemaType(schema)
		if openAPIType == "array" {
			continue
		}
		model := Model{Name: name}
		if len(schema.Enum) > 0 {
			model.IsEnum = true
			for _, raw := range schema.Enum {
				value := fmt.Sprint(raw)
				model.EnumValues = append(model.EnumValues, EnumValue{Name: enumValueName(name, value), Value: value})
			}
		} else {
			model.Fields = projectModelFields(document, schema.Ref)
		}
		models = append(models, model)
	}

	byName := make(map[string]*Model, len(models))
	for index := range models {
		byName[models[index].Name] = &models[index]
	}
	var containsSensitive func(string, map[string]bool) bool
	containsSensitive = func(name string, visiting map[string]bool) bool {
		if visiting[name] {
			return false
		}
		visiting[name] = true
		defer delete(visiting, name)
		model := byName[name]
		if model == nil {
			return false
		}
		for _, field := range model.Fields {
			if field.Sensitive || (field.ModelRef != "" && containsSensitive(field.ModelRef, visiting)) {
				return true
			}
		}
		return false
	}
	for index := range models {
		models[index].ContainsSensitive = containsSensitive(models[index].Name, make(map[string]bool))
	}
	return models
}

func visitSchemaReference(document *ir.Document, reference *ir.SchemaReference, visit func(string)) {
	if reference == nil {
		return
	}
	schema := document.Schema(reference.Ref)
	if schema == nil {
		return
	}
	if schema.Name != "" {
		visit(schema.Name)
	}
	visitSchemaReference(document, schema.Items, visit)
}

func projectModelFields(document *ir.Document, schemaRef string) []Field {
	properties := document.EffectiveProperties(schemaRef)
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)
	fields := make([]Field, 0, len(names))
	for _, name := range names {
		property := properties[name]
		openAPIType, format, goType, tsType, modelRef := projectedTypes(document, property.Schema, property.Required, property.Nullable)
		fields = append(fields, Field{
			Name: name, GoName: toGoName(name), PythonName: name, TSName: toCamelCase(name),
			Type: openAPIType, Format: format, GoType: goType, PythonType: toPythonType(openAPIType, format), TSType: tsType,
			Required: property.Required, ReadOnly: property.ReadOnly, Nullable: property.Nullable,
			Sensitive: extensionIsTrue(property.Extensions, "x-sensitive"), ModelRef: modelRef,
			JSONTag: jsonTag(name, property.Required),
		})
	}
	return fields
}

func projectedTypes(document *ir.Document, reference *ir.SchemaReference, required, nullable bool) (string, string, string, string, string) {
	schema := document.Schema(reference.Ref)
	if schema == nil {
		return "", "", "any", "unknown", ""
	}
	openAPIType, format := schemaType(schema)
	if strings.HasSuffix(reference.Ref, "GatewayPlacementIntent") {
		return openAPIType, format, "GatewayPlacementIntent", "GatewayPlacementIntent", "GatewayPlacementIntent"
	}
	modelRef := ""
	goType := ""
	tsType := ""
	if schema.Name != "" && (len(schema.Enum) > 0 || len(document.EffectiveProperties(reference.Ref)) > 0 || len(schema.AllOf) > 0) {
		modelRef = schema.Name
		goType = schema.Name
		tsType = schema.Name
	} else if openAPIType == "array" && schema.Items != nil {
		_, _, itemGoType, itemTSType, itemModelRef := projectedTypes(document, schema.Items, true, false)
		goType = "[]" + strings.TrimPrefix(itemGoType, "*")
		tsType = itemTSType + "[]"
		modelRef = itemModelRef
	} else {
		if format == "date-time" {
			goType = "time.Time"
		} else {
			goType = toGoType(openAPIType, format)
		}
		if len(schema.Enum) > 0 {
			values := make([]string, 0, len(schema.Enum))
			for _, value := range schema.Enum {
				values = append(values, strconv.Quote(fmt.Sprint(value)))
			}
			tsType = strings.Join(values, " | ")
		} else {
			tsType = toTSType(openAPIType, format)
		}
	}
	objectModel := modelRef != "" && len(schema.Enum) == 0
	if (nullable || (!required && (format == "date-time" || objectModel))) && !strings.HasPrefix(goType, "[]") {
		goType = "*" + strings.TrimPrefix(goType, "*")
	}
	if nullable {
		tsType += " | null"
	}
	return openAPIType, format, goType, tsType, modelRef
}

func extensionIsTrue(extensions map[string]ir.ExtensionValue, name string) bool {
	extension, ok := extensions[name]
	if !ok {
		return false
	}
	value, ok := extension.Value.(bool)
	return ok && value
}

func newPathParameter(name string) PathParameter {
	goName := toGoName(name)
	return PathParameter{Name: name, GoName: lowerFirst(goName), TSName: toCamelCase(name)}
}

func lastPathParameter(path string) string {
	last := path[strings.LastIndex(path, "/")+1:]
	return strings.Trim(last, "{}")
}

func goPathExpression(path string, scope []PathParameter, item *PathParameter) string {
	format := path
	arguments := make([]string, 0, len(scope)+1)
	for _, parameter := range scope {
		format = strings.ReplaceAll(format, "{"+parameter.Name+"}", "%s")
		arguments = append(arguments, "url.PathEscape("+parameter.GoName+")")
	}
	if item != nil {
		format = strings.ReplaceAll(format, "{"+item.Name+"}", "%s")
		arguments = append(arguments, "url.PathEscape("+item.GoName+")")
	}
	if len(arguments) == 0 {
		return strconv.Quote(format)
	}
	return "fmt.Sprintf(" + strconv.Quote(format) + ", " + strings.Join(arguments, ", ") + ")"
}

func tsPathExpression(path string, scope []PathParameter, item *PathParameter) string {
	result := path
	for _, parameter := range scope {
		result = strings.ReplaceAll(result, "{"+parameter.Name+"}", "${encodeURIComponent("+parameter.TSName+")}")
	}
	if item != nil {
		result = strings.ReplaceAll(result, "{"+item.Name+"}", "${encodeURIComponent("+item.TSName+")}")
	}
	return "`" + result + "`"
}

func projectResource(document *ir.Document, schema *ir.Schema, collection *ir.ResourceView) (Resource, error) {
	fields, required := projectFields(document, schema.Ref, true)
	createFields, _ := fieldsForCreate(document, schema.Name, collection.Path)
	// HyperShell local adjustment: the resource schema is a root too, so a
	// named schema that one of its fields references (for example the owners
	// of a platform service account) is emitted with the resource. The
	// resource model itself is filtered out below.
	roots := []string{schema.Name}
	if createSchema := createRequestSchema(document, collection.Path); createSchema != "" {
		roots = append(roots, createSchema)
	}
	if schema.Name == "Gateway" && document.Schema("GatewayPlacementAvailability") != nil {
		roots = append(roots, "GatewayPlacementAvailability")
		roots = append(roots, "GatewayPlacementAvailabilityRequest")
	}
	models := projectModels(document, roots)
	createSchemaName := ""
	if createSchema := createRequestSchema(document, collection.Path); createSchema != "" {
		if createSchemaModel := document.Schema(createSchema); createSchemaModel != nil {
			createSchemaName = createSchemaModel.Name
		}
	}
	filtered := models[:0]
	for _, model := range models {
		if model.Name != schema.Name && model.Name != createSchemaName {
			filtered = append(filtered, model)
		}
	}
	models = filtered
	patchFields, _ := projectFieldsByName(document, schema.Name+"PatchRequest", false)
	statusPatchFields, _ := projectFieldsByName(document, schema.Name+"StatusPatchRequest", false)

	listType := successSchemaName(document, operationAt(document, collection.Path, "GET"), "200")
	resource := Resource{
		Name: schema.Name, Plural: resourcePlural(schema.Name), PathSegment: lastLiteralSegment(collection.Path),
		AbsoluteCollectionPath: collection.Path,
		Fields:                 fields, RequiredFields: required, CreateFields: createFields, Models: models, PatchFields: patchFields,
		StatusPatchFields: statusPatchFields, HasStatusPatch: len(statusPatchFields) > 0,
		ListExtraFields: listExtraFields(document, listType),
	}
	for _, view := range document.ResourceViews {
		if view.SchemaRef != schema.Ref {
			continue
		}
		resource.HasDelete = resource.HasDelete || view.Capabilities.Has(ir.CapabilityDelete)
		resource.HasPatch = resource.HasPatch || view.Capabilities.Has(ir.CapabilityUpdate)
	}
	for _, operation := range document.Operations {
		if !operation.Capabilities.Has(ir.CapabilityAction) || !strings.Contains(operation.Path, "/"+resource.PathSegment+"/") {
			continue
		}
		action := lastLiteralSegment(operation.Path)
		if colon := strings.LastIndex(action, ":"); colon >= 0 {
			action = action[colon+1:]
		}
		if action != "" && action != "status" {
			resource.Actions = append(resource.Actions, action)
		}
	}
	sort.Strings(resource.Actions)
	return resource, nil
}

func fieldsForCreate(document *ir.Document, resourceName, path string) ([]Field, []string) {
	if resourceName != "Gateway" {
		return writableResourceFields(document, resourceName)
	}
	ref := createRequestSchema(document, path)
	if ref == "" {
		return writableResourceFields(document, resourceName)
	}
	fields, required := projectFields(document, ref, false)
	// cluster_id remains accepted by the server only as a deprecated
	// compatibility path for legacy internal callers. Generated create clients
	// must not expose it as a placement decision; placement is represented by
	// the intent field instead.
	filtered := fields[:0]
	for _, field := range fields {
		if field.Name != "cluster_id" {
			filtered = append(filtered, field)
		}
	}
	fields = filtered
	filteredRequired := required[:0]
	for _, name := range required {
		if name != "cluster_id" {
			filteredRequired = append(filteredRequired, name)
		}
	}
	required = filteredRequired
	for index := range fields {
		if fields[index].Name == "name" || fields[index].Name == "placement" {
			fields[index].Required = true
		}
		if fields[index].Name == "placement" {
			fields[index].GoType = "GatewayPlacementIntent"
			fields[index].TSType = "GatewayPlacementIntent"
			fields[index].ModelRef = "GatewayPlacementIntent"
		}
	}
	return fields, required
}

func writableResourceFields(document *ir.Document, resourceName string) ([]Field, []string) {
	fields, required := projectFieldsByName(document, resourceName, true)
	writable := make([]Field, 0, len(fields))
	writableRequired := make([]string, 0, len(required))
	for _, field := range fields {
		if field.ReadOnly {
			continue
		}
		writable = append(writable, field)
		if field.Required {
			writableRequired = append(writableRequired, field.Name)
		}
	}
	return writable, writableRequired
}

func createRequestSchema(document *ir.Document, path string) string {
	operation := operationAt(document, path, "POST")
	if operation == nil || operation.RequestBody == nil {
		return ""
	}
	for _, content := range operation.RequestBody.Content {
		if content.Schema == nil || content.Schema.Ref == "" {
			continue
		}
		return content.Schema.Ref
	}
	return ""
}

func projectFieldsByName(document *ir.Document, name string, includeReadOnly bool) ([]Field, []string) {
	for _, schema := range document.Schemas {
		if schema.Name == name {
			return projectFields(document, schema.Ref, includeReadOnly)
		}
	}
	return nil, nil
}

func projectFields(document *ir.Document, schemaRef string, includeReadOnly bool) ([]Field, []string) {
	properties := document.EffectiveProperties(schemaRef)
	names := make([]string, 0, len(properties))
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)

	var fields []Field
	var required []string
	for _, name := range names {
		property := properties[name]
		if isObjectReferenceField(name) || (!includeReadOnly && property.ReadOnly) {
			continue
		}
		openAPIType, format, goType, tsType, modelRef := projectedTypes(document, property.Schema, property.Required, property.Nullable)
		field := Field{
			Name: name, GoName: toGoName(name), PythonName: name, TSName: toCamelCase(name),
			Type: openAPIType, Format: format,
			GoType: goType, PythonType: toPythonType(openAPIType, format), TSType: tsType,
			Required: property.Required, ReadOnly: property.ReadOnly, ModelRef: modelRef, JSONTag: jsonTag(name, property.Required),
		}
		if !includeReadOnly {
			field.Required = false
			field.JSONTag = jsonTag(name, false)
		}
		fields = append(fields, field)
		if property.Required {
			required = append(required, name)
		}
	}
	return fields, required
}

func primaryCollectionViews(document *ir.Document, apiPrefix string) []*ir.ResourceView {
	bySchema := make(map[string]*ir.ResourceView)
	for _, view := range document.ResourceViews {
		if view.Kind != ir.ResourceCollection || !view.Capabilities.Has(ir.CapabilityList) {
			continue
		}
		remainder := strings.TrimPrefix(view.Path, strings.TrimSuffix(apiPrefix, "/")+"/")
		if remainder == view.Path || remainder == "" {
			continue
		}
		// Accept paths that are exactly two segments past the prefix, e.g. "v1/gateways"
		// or "ext/agent_runtimes". Three or more segments are nested/scoped resources.
		if strings.Count(remainder, "/") != 1 {
			continue
		}
		if current := bySchema[view.SchemaRef]; current == nil || view.Path < current.Path {
			bySchema[view.SchemaRef] = view
		}
	}
	result := make([]*ir.ResourceView, 0, len(bySchema))
	for _, view := range bySchema {
		result = append(result, view)
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := document.Schema(result[i].SchemaRef), document.Schema(result[j].SchemaRef)
		return left.Name < right.Name
	})
	return result
}

func schemaType(schema *ir.Schema) (string, string) {
	if schema == nil {
		return "", ""
	}
	typeName := ""
	if len(schema.Types) > 0 {
		typeName = schema.Types[0]
	}
	return typeName, schema.Format
}

func lastLiteralSegment(path string) string {
	path = strings.TrimSuffix(path, "/")
	if index := strings.LastIndexByte(path, '/'); index >= 0 {
		path = path[index+1:]
	}
	return strings.Trim(path, "{}")
}

func inferAPIPrefixFromIR(specPath string) string {
	document, err := ir.Load(specPath, ir.LoadOptions{})
	if err != nil {
		return "/api/v1"
	}
	for _, operation := range document.Operations {
		if strings.HasPrefix(operation.Path, "/api/") {
			parts := strings.Split(operation.Path, "/")
			if len(parts) >= 4 {
				return "/" + parts[1] + "/" + parts[2] + "/" + parts[3]
			}
		}
	}
	return "/api/v1"
}

func resourcePlural(name string) string {
	if strings.HasSuffix(name, "Settings") || strings.HasSuffix(name, "Data") ||
		strings.HasSuffix(name, "Metadata") || strings.HasSuffix(name, "Info") {
		return name
	}
	if strings.HasSuffix(name, "s") {
		return name + "es"
	}
	if strings.HasSuffix(name, "y") {
		prefix := name[:len(name)-1]
		lastChar := name[len(name)-2]
		if lastChar != 'a' && lastChar != 'e' && lastChar != 'i' && lastChar != 'o' && lastChar != 'u' {
			return prefix + "ies"
		}
	}
	return name + "s"
}

var objectReferenceFields = map[string]bool{
	"id": true, "kind": true, "href": true, "created_at": true, "updated_at": true,
}

func isObjectReferenceField(name string) bool {
	return objectReferenceFields[name]
}
