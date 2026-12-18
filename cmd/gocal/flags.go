package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type flagValidator interface {
	Validate(string) error
}

type validatedStringValue struct {
	dst      *string
	validate func(string) error
}

func (v *validatedStringValue) String() string {
	if v == nil || v.dst == nil {
		return ""
	}
	return *v.dst
}

func (v *validatedStringValue) Set(raw string) error {
	if err := v.Validate(raw); err != nil {
		return err
	}
	if v.dst != nil {
		v.write(raw)
	}
	return nil
}

func (v *validatedStringValue) write(raw string) {
	dst := v.dst
	if dst != nil {
		(*dst) = raw
	}
}

func (v *validatedStringValue) Validate(raw string) error {
	if v == nil || v.validate == nil {
		return nil
	}
	return v.validate(raw)
}

func (v *validatedStringValue) Type() string {
	return "string"
}

func executeRoot(ctx context.Context, root *cobra.Command, args []string) error {
	if root == nil {
		return errors.New("nil root command")
	}
	cleaned, err := stripDisabledFlags(root, args)
	if err != nil {
		return err
	}
	root.SetArgs(cleaned)
	return root.ExecuteContext(ctx)
}

func stripDisabledFlags(root *cobra.Command, args []string) ([]string, error) {
	if root == nil {
		return nil, errors.New("nil root command")
	}
	cmd := root
	out := make([]string, 0, len(args))
	positionalStarted := false
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			out = append(out, args[i:]...)
			break
		}
		if strings.HasPrefix(tok, "--/") || strings.HasPrefix(tok, "-/") {
			nextIdx, err := consumeDisabledFlag(cmd, args, i)
			if err != nil {
				return nil, err
			}
			i = nextIdx
			continue
		}
		if strings.HasPrefix(tok, "-") && tok != "-" {
			out = append(out, tok)
			if enabledFlagTakesNextArg(cmd, tok) && i+1 < len(args) {
				i++
				out = append(out, args[i])
			}
			continue
		}
		out = append(out, tok)
		if !positionalStarted {
			if sub := findSubcommand(cmd, tok); sub != nil {
				cmd = sub
			} else {
				positionalStarted = true
			}
		}
	}
	return out, nil
}

func consumeDisabledFlag(cmd *cobra.Command, args []string, idx int) (int, error) {
	tok := args[idx]
	short := !strings.HasPrefix(tok, "--/")
	raw := strings.TrimPrefix(tok, "--/")
	if short {
		raw = strings.TrimPrefix(tok, "-/")
	}
	name, inlineVal, hasInlineVal := strings.Cut(raw, "=")
	if name == "" {
		return idx, fmt.Errorf("unknown flag: %s", tok)
	}
	f := lookupFlag(cmd, name, short)
	if f == nil {
		if short && len(name) == 1 {
			return idx, fmt.Errorf("unknown shorthand flag: %q in -/%s", name, name)
		}
		return idx, fmt.Errorf("unknown flag: %s", tok)
	}
	val := f.NoOptDefVal
	if hasInlineVal {
		val = inlineVal
	} else if f.NoOptDefVal == "" {
		if idx+1 >= len(args) {
			return idx, fmt.Errorf("flag needs an argument: %s", tok)
		}
		idx++
		val = args[idx]
	}
	if err := validateFlagValue(f, val); err != nil {
		return idx, err
	}
	return idx, nil
}

func validateFlagValue(f *pflag.Flag, val string) error {
	if v, ok := f.Value.(flagValidator); ok {
		if err := v.Validate(val); err != nil {
			return fmt.Errorf("invalid argument %q for \"--%s\" flag: %w", val, f.Name, err)
		}
		return nil
	}
	var err error
	switch f.Value.Type() {
	case "string":
		return nil
	case "bool":
		_, err = strconv.ParseBool(val)
	case "int":
		_, err = strconv.ParseInt(val, 0, strconv.IntSize)
	case "int8":
		_, err = strconv.ParseInt(val, 0, 8)
	case "int16":
		_, err = strconv.ParseInt(val, 0, 16)
	case "int32":
		_, err = strconv.ParseInt(val, 0, 32)
	case "int64":
		_, err = strconv.ParseInt(val, 0, 64)
	case "uint":
		_, err = strconv.ParseUint(val, 0, strconv.IntSize)
	case "uint8":
		_, err = strconv.ParseUint(val, 0, 8)
	case "uint16":
		_, err = strconv.ParseUint(val, 0, 16)
	case "uint32":
		_, err = strconv.ParseUint(val, 0, 32)
	case "uint64":
		_, err = strconv.ParseUint(val, 0, 64)
	case "float32":
		_, err = strconv.ParseFloat(val, 32)
	case "float64":
		_, err = strconv.ParseFloat(val, 64)
	case "duration":
		_, err = time.ParseDuration(val)
	default:
		prev := f.Value.String()
		err = f.Value.Set(val)
		if err == nil {
			_ = f.Value.Set(prev)
		}
	}
	if err != nil {
		return fmt.Errorf("invalid argument %q for \"--%s\" flag: %w", val, f.Name, err)
	}
	return nil
}

func lookupFlag(cmd *cobra.Command, name string, short bool) *pflag.Flag {
	cmd.InitDefaultHelpFlag()
	if short && len(name) == 1 {
		if f := cmd.Flags().ShorthandLookup(name); f != nil {
			return f
		}
		if f := cmd.InheritedFlags().ShorthandLookup(name); f != nil {
			return f
		}
	}
	if f := cmd.Flags().Lookup(name); f != nil {
		return f
	}
	return cmd.InheritedFlags().Lookup(name)
}

func enabledFlagTakesNextArg(cmd *cobra.Command, tok string) bool {
	if strings.Contains(tok, "=") {
		return false
	}
	if strings.HasPrefix(tok, "--") {
		f := lookupFlag(cmd, tok[2:], false)
		return f != nil && f.NoOptDefVal == ""
	}
	shorts := tok[1:]
	for i := 0; i < len(shorts); i++ {
		f := lookupFlag(cmd, shorts[i:i+1], true)
		if f == nil {
			return false
		}
		if f.NoOptDefVal == "" {
			return i == len(shorts)-1
		}
	}
	return false
}

func findSubcommand(cmd *cobra.Command, name string) *cobra.Command {
	for _, sub := range cmd.Commands() {
		if !sub.IsAvailableCommand() && sub.Name() != "help" {
			continue
		}
		if sub.Name() == name {
			return sub
		}
		for _, alias := range sub.Aliases {
			if alias == name {
				return sub
			}
		}
	}
	return nil
}
