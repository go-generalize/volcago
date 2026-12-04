package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/go-generalize/volcago/generator"
	"github.com/go-generalize/volcago/internal/cliflags"
)

var flags = cliflags.Register(flag.CommandLine)

func main() {
	flag.Parse()

	if *flags.ShowVersion {
		fmt.Printf("Firestore Model Generator: %s\n", AppVersion)
		return
	}

	l := flag.NArg()
	if l < 1 {
		fmt.Fprintln(os.Stderr, "You have to specify the struct name of target")
		os.Exit(1)
	}

	gen, err := generator.NewGenerator(".")

	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize generator: %+v\n", err)
		os.Exit(1)
	}
	gen.AppVersion = AppVersion

	structName := flag.Arg(0)

	err = gen.Generate(structName, flags.GenerateOption())

	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to generate repository for %s: %+v\n", structName, err)
		os.Exit(1)
	}
}
