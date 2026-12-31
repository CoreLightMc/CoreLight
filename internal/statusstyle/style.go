// Package statusstyle shares report colours between terminals and Bedrock chat.
package statusstyle

import (
	"fmt"
	"strings"
)

type Palette struct{ Label, Value, Healthy, Warning, Error, Brand string }

var Bedrock = Palette{"§f", "§b", "§a", "§e", "§c", "§d"}

func (p Palette) Line(line string) string {
	parts := strings.Split(line, " | ")
	for i, part := range parts {
		label, value, ok := strings.Cut(part, ": ")
		if !ok {
			parts[i] = p.Value + part
			for _, prefix := range []string{"Download ", "Go heap "} {
				if after, found := strings.CutPrefix(part, prefix); found {
					parts[i] = p.Label + prefix + p.Value + after
					break
				}
			}
			continue
		}
		shade := p.Value
		if label == "Current TPS" || label == "Average TPS (1m)" || strings.HasPrefix(label, "World ") && strings.Contains(value, " TPS") {
			var tps float64
			if _, err := fmt.Sscan(value, &tps); err == nil {
				switch {
				case tps < 15:
					shade = p.Error
				case tps < 18:
					shade = p.Warning
				default:
					shade = p.Healthy
				}
			}
		}
		title := p.Label + label + ": "
		switch label {
		case "Network", "Memory":
			if field, rest, found := strings.Cut(value, " "); found {
				title += field + " "
				value = rest
			}
		case "CoreLight":
			title = p.Brand + label + p.Label + ": "
		}
		parts[i] = title + shade + value
	}
	return strings.Join(parts, p.Label+" | ")
}
