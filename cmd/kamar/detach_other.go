//go:build !unix && !windows

package main

import "syscall"

func detachedAttr() *syscall.SysProcAttr { return nil }
