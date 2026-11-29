// Package reserved holds the bank-name prefix that marks isolated project
// memory and the redaction applied to any stored body that names it. It is a
// leaf package (standard library only) so the telemetry writer can import it
// without an import cycle through internal/memory.
package reserved

import "strings"

// Prefix marks banks that existing `cc-` readers never list, so isolated
// project memory stays out of shared recall.
const Prefix = "cci-"

// BodyRedaction replaces a stored request, response or error body that names a
// reserved bank.
const BodyRedaction = "[redacted: isolated memory]"

// RedactBody returns BodyRedaction when body contains Prefix anywhere, ignoring
// case, and body unchanged otherwise. A normal word that contains the prefix is
// also redacted: over-redaction is accepted. The marker does not contain the
// prefix, so a redacted body is never wrapped again.
func RedactBody(body string) string {
	if strings.Contains(strings.ToLower(body), Prefix) {
		return BodyRedaction
	}
	return body
}
