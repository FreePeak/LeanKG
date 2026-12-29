package core

import (
	"fmt"
	"slices"
	"strings"
)

// relTypes are the relation types the indexers and importers write, the values
// args.rel_type takes; a test holds the list to the source.
var relTypes = []string{
	"calls", "references", "implements", "imports", "contains", "defines", "has_method", "has_property",
	"documents", "documented_by", "tested_by", "implemented_by", "service_calls", "conflicts_with",
	"co_changed_with", "modified_in", "authored_by", "decided_about",
	"has_step", "next_step", "branches_to", "has_failure_mode", "handled_by_playbook", "owns_concept",
	"implements_concept", "exposes_endpoint", "reads_from", "writes_to", "documents_concept",
	"has_known_issue", "resolved_by_playbook",
	"part_of", "uses", "depends_on", "produces", "configures", "validates",
	"has_dependency", "uses_plugin", "depends_on_module", "uses_library", "inflates_layout",
	"uses_viewbinding", "on_click_handler", "declares_component", "requires_permission",
	"declares_feature", "has_application_class", "declares_intent_filter", "has_metadata",
	"room_entity_has_foreign_key", "room_database_contains_entity", "room_database_contains_dao",
	"room_dao_queries_entity", "hilt_module_provides", "hilt_provides", "hilt_injected",
	"hilt_field_injected", "nav_action", "requires_arg", "deep_link", "navigates_to", "presents",
	"workmanager_works_on", "defines_string", "defines_color", "defines_dimen", "defines_style",
	"defines_theme", "defines_bool", "defines_integer", "defines_array", "inherits_from",
}

// checkRelType refuses a rel_type no edge has: it would answer an empty list
// that reads as "no caller".
func checkRelType(rel string) error {
	if rel == "" || slices.Contains(relTypes, rel) {
		return nil
	}
	return badValue(fmt.Sprintf("unknown rel_type %q (valid: %s)", rel, strings.Join(relTypes, ", ")),
		"send args.rel_type as one of them, or drop it")
}
