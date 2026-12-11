package config

import (
	"fmt"
	"net"
	"strings"
)

func validateTrustedProxies(trustedProxies []string) error {
	return validateIPOrCIDRList("trusted-proxies", trustedProxies)
}

func validateIPOrCIDRList(field string, entries []string) error {
	for _, entry := range entries {
		if entry == "" || strings.TrimSpace(entry) != entry {
			return fmt.Errorf("invalid %s entry %q: expected an IP address or CIDR", field, entry)
		}
		if net.ParseIP(entry) != nil {
			continue
		}
		if _, _, errParseCIDR := net.ParseCIDR(entry); errParseCIDR != nil {
			return fmt.Errorf("invalid %s entry %q: %w", field, entry, errParseCIDR)
		}
	}
	return nil
}
