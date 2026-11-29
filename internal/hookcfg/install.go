// Package hookcfg 负责把 trops 写入 Trae 的 hooks.json，并保留用户已有配置。
package hookcfg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 事件名与 matcher 固定，避免用户改坏匹配范围。
const (
	EventPreToolUse  = "PreToolUse"
	EventPostToolUse = "PostToolUse"

	MatcherPre  = "^(RunCommand|Read|Grep)$"
	MatcherPost = "*"
)

// Path 返回 hooks.json 的位置。
func Path(projectDir string, global bool) (string, error) {
	if global {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".trae-cn", "hooks.json"), nil
	}
	return filepath.Join(projectDir, ".trae", "hooks.json"), nil
}

// Command 生成写进 hooks.json 的命令行。
func Command(bin, mode string) string {
	return fmt.Sprintf("%s hook --mode %s", quote(bin), mode)
}

// Install 写入或更新 trops 的 hook 配置，保留文件里的其它 hook。
// 重复执行是幂等的：同一个 trops 条目只会被更新，不会重复添加。
func Install(projectDir, bin, mode string, global bool) (string, error) {
	path, err := Path(projectDir, global)
	if err != nil {
		return "", err
	}

	cfg := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &cfg); err != nil {
			return "", fmt.Errorf("现有 hooks.json 不是合法 JSON，已中止以免覆盖: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	if _, ok := cfg["version"]; !ok {
		cfg["version"] = 1
	}

	hooks, _ := cfg["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		cfg["hooks"] = hooks
	}

	upsert(hooks, EventPreToolUse, MatcherPre, Command(bin, mode))
	upsert(hooks, EventPostToolUse, MatcherPost, Command(bin, mode))

	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

func upsert(hooks map[string]any, event, matcher, command string) {
	groups, _ := hooks[event].([]any)

	for _, g := range groups {
		group, ok := g.(map[string]any)
		if !ok {
			continue
		}
		entries, _ := group["hooks"].([]any)
		for _, e := range entries {
			entry, ok := e.(map[string]any)
			if !ok {
				continue
			}
			if c, _ := entry["command"].(string); isTropsCommand(c) {
				entry["command"] = command
				if _, ok := entry["type"]; !ok {
					entry["type"] = "command"
				}
				if _, ok := entry["timeout"]; !ok {
					entry["timeout"] = 10
				}
				hooks[event] = groups
				return
			}
		}
	}

	hooks[event] = append(groups, map[string]any{
		"matcher": matcher,
		"hooks": []any{map[string]any{
			"type":    "command",
			"command": command,
			"timeout": 10,
		}},
	})
}

func isTropsCommand(cmd string) bool {
	return strings.Contains(cmd, "trops hook")
}

func quote(p string) string {
	if strings.ContainsAny(p, " \t") {
		return `"` + p + `"`
	}
	return p
}
