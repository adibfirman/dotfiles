package slot

import (
	"strings"
	"testing"
)

// TestClassify checks the class of common commands. A command that may never exit gets no slot.
func TestClassify(t *testing.T) {
	tests := []struct {
		tool string
		args []string
		want Class
	}{
		{tool: "pnpm", args: []string{"install"}, want: ClassHeavy},
		{tool: "pnpm", args: []string{"i", "--frozen-lockfile"}, want: ClassHeavy},
		{tool: "npm", args: []string{"ci"}, want: ClassHeavy},
		{tool: "yarn", want: ClassHeavy},
		{tool: "npm", want: ClassNone},
		{tool: "pnpm", args: []string{"--version"}, want: ClassNone},
		{tool: "pnpm", args: []string{"test"}, want: ClassMedium},
		{tool: "pnpm", args: []string{"build"}, want: ClassHeavy},
		{tool: "npm", args: []string{"run", "build:prod"}, want: ClassHeavy},
		{tool: "npm", args: []string{"run", "dev"}, want: ClassNone},
		{tool: "pnpm", args: []string{"dev"}, want: ClassNone},
		{tool: "npm", args: []string{"start"}, want: ClassNone},
		{tool: "pnpm", args: []string{"--filter", "web", "build"}, want: ClassHeavy},
		{tool: "pnpm", args: []string{"lint"}, want: ClassMedium},
		{tool: "pnpm", args: []string{"exec", "vitest", "run"}, want: ClassMedium},
		{tool: "npx", args: []string{"vitest@1.6.0", "run"}, want: ClassMedium},
		{tool: "npx", args: []string{"next", "build"}, want: ClassHeavy},
		{tool: "npx", args: []string{"next", "dev"}, want: ClassNone},
		{tool: "bun", args: []string{"build", "./src/index.ts"}, want: ClassHeavy},
		{tool: "bun", args: []string{"test"}, want: ClassMedium},
		{tool: "go", args: []string{"test", "./..."}, want: ClassLight},
		{tool: "go", args: []string{"test", "-run", "TestX", "./pkg"}, want: ClassLight},
		{tool: "go", args: []string{"mod", "download"}, want: ClassLight},
		{tool: "go", args: []string{"env", "GOPATH"}, want: ClassNone},
		{tool: "go", args: []string{"run", "."}, want: ClassNone},
		{tool: "docker", args: []string{"build", "."}, want: ClassHeavy},
		{tool: "docker", args: []string{"compose", "build"}, want: ClassHeavy},
		{tool: "docker", args: []string{"compose", "up"}, want: ClassNone},
		{tool: "/opt/homebrew/bin/pnpm", args: []string{"install"}, want: ClassHeavy},
		{tool: "cargo", args: []string{"build"}, want: ClassNone},
		{tool: "yarn", args: []string{"--version"}, want: ClassNone},
		{tool: "npx", args: []string{"tsc", "-w"}, want: ClassNone},
		{tool: "pnpm", args: []string{"test", "--", "--watch"}, want: ClassNone},
		{tool: "bun", args: []string{"build", "--watch", "./src/index.ts"}, want: ClassNone},
		{tool: "npx", args: []string{"playwright", "show-report"}, want: ClassNone},
		{tool: "pnpm", args: []string{"add", "-w", "lodash"}, want: ClassHeavy},
		{tool: "npm", args: []string{"install", "-w", "packages/app"}, want: ClassHeavy},
		{tool: "npm", args: []string{"run", "build", "-w", "app"}, want: ClassHeavy},
		{tool: "pnpm", args: []string{"exec", "tsc", "-w"}, want: ClassNone},
	}
	for _, tt := range tests {
		t.Run(tt.tool+" "+strings.Join(tt.args, " "), func(t *testing.T) {
			if got := Classify(tt.tool, tt.args); got != tt.want {
				t.Errorf("Classify(%q, %q) = %q, want %q", tt.tool, tt.args, got, tt.want)
			}
		})
	}
}
