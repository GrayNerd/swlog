//go:build !linux || gtk3 || server || purego

package main

import "unsafe"

func prepareNoFocus(ptr unsafe.Pointer) {}

func showNoFocus(ptr unsafe.Pointer) {}

func windowXID(ptr unsafe.Pointer) uint64 { return 0 }
