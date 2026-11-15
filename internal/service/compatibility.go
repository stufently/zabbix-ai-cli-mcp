package service

import (
	"context"
	"strings"

	"github.com/stufently/zabbix-ai-cli-mcp/internal/errs"
)

// Raw calls keep their exact API semantics. Do not silently translate an old
// mass-update payload into an operation with different replacement semantics.
func (s *Service) requireAPIMethod(ctx context.Context, method string) error {
	m := strings.ToLower(strings.TrimSpace(method))
	replacement := ""
	switch m {
	case "host.massupdate":
		replacement = "host.update"
	case "hostgroup.massupdate":
		replacement = "hostgroup.update, hostgroup.massadd or hostgroup.massremove"
	case "template.massupdate":
		replacement = "template.update, template.massadd or template.massremove"
	case "templategroup.massupdate":
		replacement = "templategroup.update, templategroup.massadd or templategroup.massremove"
	default:
		if strings.HasPrefix(m, "hostinterface.") && m != "hostinterface.get" {
			replacement = "host.update with the documented interfaces payload"
		}
	}
	if replacement == "" {
		return nil
	}
	// Re-read for both planning and applying: the server may have been
	// upgraded while this MCP process or a saved plan remained alive.
	v, err := s.apiVersion(ctx, true)
	if err != nil {
		return err
	}
	if v.AtLeast(8, 0) {
		return errs.Unsupported("%s is unavailable in Zabbix %s", method, v.String()).
			WithSuggestion("use %s; build a new request using that method's parameters", replacement)
	}
	return nil
}
