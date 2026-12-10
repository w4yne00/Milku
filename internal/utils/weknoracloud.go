package utils

import (
	"net/url"
	"strings"
)

// IsWeKnoraCloudAddress recognizes stored HTTP URLs and host:port addresses.
func IsWeKnoraCloudAddress(address string) bool {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") && !strings.HasPrefix(address, "//") {
		address = "//" + address
	}
	u, err := url.Parse(address)
	return err == nil && strings.EqualFold(strings.TrimRight(u.Hostname(), "."), "weknora.weixin.qq.com")
}
