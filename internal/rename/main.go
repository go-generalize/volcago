// Command rename renames the file SRC to DST, which must not exist, with one rename system call.
// scripts/gen_samples.sh moves files aside with it: mv falls back to copying and removing the
// file when the rename fails, which an interruption can cut short, and removing it after a hard
// link would remove a file that replaced it in between.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: rename SRC DST")
		os.Exit(2)
	}
	if err := rename(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintf(os.Stderr, "rename: %v\n", err)
		os.Exit(1)
	}
}

func rename(src, dst string) error {
	if _, err := os.Lstat(dst); !errors.Is(err, fs.ErrNotExist) {
		if err == nil {
			return fmt.Errorf("%s exists", dst)
		}

		return err
	}

	return os.Rename(src, dst)
}
