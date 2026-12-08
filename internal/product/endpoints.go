package product

import (
	"net/url"
	"strings"
)

// HasDeploymentEndpoint accepts an explicit endpoint other than the vendor's hosted service.
// Connection validation still belongs to the integration.
func HasDeploymentEndpoint(raw string, hostedDomains ...string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	endpoint, err := url.Parse(raw)
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(endpoint.Hostname()), ".")
	for _, domain := range hostedDomains {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return false
		}
	}
	return host != ""
}
