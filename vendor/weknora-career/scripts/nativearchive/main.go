// nativearchive prepares a Linux Rust staticlib for native cgo linking without
// permitting the linker to interpret embedded LLVM IR.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func main() {
	input := flag.String("input", "", "Cargo's unchanged static archive")
	output := flag.String("output", "", "verified native archive output")
	target := flag.String("target", "", "Linux Rust target triple")
	checkOnly := flag.Bool("check-only", false, "inspect native objects without producing an output")
	verifyOnly := flag.Bool("verify-only", false, "compare existing input/output without running objcopy or writing files")
	flag.Parse()
	if flag.NArg() != 0 || *input == "" || (!*checkOnly && *output == "") || (*checkOnly && *verifyOnly) {
		fmt.Fprintln(os.Stderr, "nativearchive: input, output and target are required")
		os.Exit(2)
	}
	if *verifyOnly {
		if err := verifyExisting(*input, *output, *target); err != nil {
			fmt.Fprintln(os.Stderr, "nativearchive:", err)
			os.Exit(1)
		}
		fmt.Println("Verified existing output: native sections, symbols, relocations and GNU index unchanged")
		return
	}
	if *checkOnly {
		machine, err := targetMachine(*target)
		if err == nil {
			var proof archiveProof
			proof, err = inspectArchive(*input, machine, true)
			if err == nil {
				fmt.Printf("Inspected input: %d native ELF members (%d proven native-empty); %d removable LLVM metadata sections\n", len(proof.members), proof.empty, proof.metadata)
				return
			}
		}
		fmt.Fprintln(os.Stderr, "nativearchive:", err)
		os.Exit(1)
	}
	if err := sanitize(*input, *output, *target); err != nil {
		fmt.Fprintln(os.Stderr, "nativearchive:", err)
		os.Exit(1)
	}
}

func verifyExisting(input, output, target string) error {
	machine, err := targetMachine(target)
	if err != nil {
		return err
	}
	before, err := inspectArchive(input, machine, true)
	if err != nil {
		return fmt.Errorf("input rejected: %w", err)
	}
	after, err := inspectArchive(output, machine, false)
	if err != nil {
		return fmt.Errorf("output rejected: %w", err)
	}
	return compareArchives(before, after)
}

func sanitize(input, output, target string) error {
	machine, err := targetMachine(target)
	if err != nil {
		return err
	}
	in, err := filepath.Abs(input)
	if err != nil {
		return err
	}
	out, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	if in == out {
		return fmt.Errorf("input and output must differ; Cargo's archive stays unchanged")
	}
	if outputInfo, err := os.Lstat(out); err == nil {
		inputInfo, inputErr := os.Stat(in)
		if inputErr != nil {
			return inputErr
		}
		if !outputInfo.Mode().IsRegular() || os.SameFile(inputInfo, outputInfo) {
			return fmt.Errorf("output must be a distinct regular file, not an alias of the input")
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	before, err := inspectArchive(in, machine, true)
	if err != nil {
		return fmt.Errorf("input rejected: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".nativearchive-*.a")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Close(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	// GNU objcopy preserves member order and native relocations. Never use
	// --strip-all, extraction/repacking, format conversion or wildcard removal.
	cmd := exec.CommandContext(ctx, "objcopy", "--remove-section=.llvmbc", "--remove-section=.llvmcmd", in, name)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("objcopy failed: %w", err)
	}
	after, err := inspectArchive(name, machine, false)
	if err != nil {
		return fmt.Errorf("output rejected: %w", err)
	}
	if err := compareArchives(before, after); err != nil {
		return err
	}
	if err := os.Chmod(name, 0644); err != nil {
		return err
	}
	if err := os.Rename(name, out); err != nil {
		return err
	}
	fmt.Printf("Verified native archive: %d members (%d native-empty); %d LLVM metadata sections removed\n", len(after.members), after.empty, before.metadata)
	return nil
}
