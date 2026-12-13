//go:build !windows

package wsl

import "context"

func List(context.Context) ([]Distribution, error)    { return nil, ErrWindowsOnly }
func BuildPlan(context.Context, string) (Plan, error) { return Plan{}, ErrWindowsOnly }
func Compact(context.Context, Plan) (Result, error)   { return Result{}, ErrWindowsOnly }
