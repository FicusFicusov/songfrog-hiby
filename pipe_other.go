//go:build !linux

package main

import "io"

func prepareStreamPipe(io.Reader) {}
