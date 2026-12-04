//go:build linux

// Command xattrs prints the extended attributes of each path, one "path<TAB>name<TAB>value" per
// line with the value in hex, and fails if it cannot read them. scripts/gen_samples.sh runs it on
// Linux to check what publishing would lose or change: ls does not show them all, and getfattr
// may be missing.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

func main() {
	status := 0
	for _, path := range os.Args[1:] {
		names, err := list(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "xattrs: %s: %v\n", path, err)
			status = 1

			continue
		}
		for _, name := range names {
			// The security label comes from the system's policy, not from the file.
			if name == "security.selinux" {
				continue
			}
			value, err := get(path, name)
			if err != nil {
				fmt.Fprintf(os.Stderr, "xattrs: %s: %s: %v\n", path, name, err)
				status = 1

				continue
			}
			fmt.Printf("%s\t%s\t%x\n", path, name, value)
		}
	}
	os.Exit(status)
}

// get returns the value of the extended attribute name of path.
func get(path, name string) ([]byte, error) {
	for {
		size, err := syscall.Getxattr(path, name, nil)
		if err != nil || size == 0 {
			return nil, err
		}
		buf := make([]byte, size)
		n, err := syscall.Getxattr(path, name, buf)
		if errors.Is(err, syscall.ERANGE) {
			continue // the value grew meanwhile
		}
		if err != nil {
			return nil, err
		}

		return buf[:n], nil
	}
}

// list returns the names of the extended attributes of path.
func list(path string) ([]string, error) {
	for {
		size, err := syscall.Listxattr(path, nil)
		if errors.Is(err, syscall.ENOTSUP) {
			return nil, nil // the file system has none
		}
		if err != nil || size == 0 {
			return nil, err
		}
		buf := make([]byte, size)
		n, err := syscall.Listxattr(path, buf)
		if errors.Is(err, syscall.ERANGE) {
			continue // the list grew meanwhile
		}
		if err != nil {
			return nil, err
		}

		var names []string
		for _, name := range strings.Split(string(buf[:n]), "\x00") {
			if name != "" {
				names = append(names, name)
			}
		}

		return names, nil
	}
}
