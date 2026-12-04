//go:build linux

// Command xattrs prints the extended attributes of each path, one "path<TAB>name<TAB>value" per
// line with the value in hex, and fails if it cannot read them. scripts/gen_samples.sh runs it on
// Linux to check what publishing would lose or change: ls does not show them all, and getfattr
// may be missing.
//
// With -flags first, it prints instead each path that is append-only or immutable (chattr +a or
// +i), as "path<TAB>flags" with the letters a and i: entries cannot be removed from such a
// directory, and lsattr may be missing.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"unsafe"
)

const (
	flagImmutable = 0x10 // FS_IMMUTABLE_FL
	flagAppend    = 0x20 // FS_APPEND_FL
)

func main() {
	args := os.Args[1:]
	show := attrs
	if len(args) > 0 && args[0] == "-flags" {
		args, show = args[1:], flags
	}
	status := 0
	for _, path := range args {
		if err := show(path); err != nil {
			fmt.Fprintf(os.Stderr, "xattrs: %s: %v\n", path, err)
			status = 1
		}
	}
	os.Exit(status)
}

// attrs prints the extended attributes of path.
func attrs(path string) error {
	names, err := list(path)
	if err != nil {
		return err
	}
	for _, name := range names {
		// The security label comes from the system's policy, not from the file.
		if name == "security.selinux" {
			continue
		}
		value, err := get(path, name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fmt.Printf("%s\t%s\t%x\n", path, name, value)
	}

	return nil
}

// flags prints path if it is append-only or immutable.
func flags(path string) error {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)

	// FS_IOC_GETFLAGS is _IOR('f', 1, long); the kernel writes an int.
	var v int32
	request := uintptr(2)<<30 | unsafe.Sizeof(uintptr(0))<<16 | uintptr('f')<<8 | 1
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(&v)))
	switch {
	case errno == syscall.ENOTTY || errno == syscall.ENOTSUP || errno == syscall.EINVAL:
		return nil // the file system has no such flags
	case errno != 0:
		return errno
	}
	letters := ""
	if v&flagAppend != 0 {
		letters += "a"
	}
	if v&flagImmutable != 0 {
		letters += "i"
	}
	if letters != "" {
		fmt.Printf("%s\t%s\n", path, letters)
	}

	return nil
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
