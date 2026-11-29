// Package project 负责解析 Trae hook 的项目根目录。
package project

import "os"

// Dir 依次尝试 TRAE_PROJECT_DIR、hook stdin 的 cwd、进程 cwd。
func Dir(cwd string) string {
	if v := os.Getenv("TRAE_PROJECT_DIR"); v != "" {
		return v
	}
	if cwd != "" {
		return cwd
	}
	if wd, err := os.Getwd(); err == nil {
		return wd
	}
	return "."
}
