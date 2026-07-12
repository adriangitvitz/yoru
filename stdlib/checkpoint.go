package stdlib

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/adriangitvitz/yoru/interpreter"
)

// CheckpointProvider implements the Checkpoint effect namespace (governance
// Item 6). It persists the serializable-data subset of a Yoru value to disk
// so a long-running, governed workflow can be recovered after a crash and
// resume without repeating already-committed work.
//
//	Checkpoint.save(path, value) -> Result[Nil, Error]   // fails loud on a
//	                                                       // non-serializable value
//	Checkpoint.load(path)        -> Option[value]         // None when absent
//
// Because it is an effect namespace, checkpointing is itself governed: a tool
// that checkpoints must declare `effect: [Checkpoint]` and hold a capability
// authorizing it, exactly like any other effect.
type CheckpointProvider struct{}

func (p *CheckpointProvider) EffectName() string { return "Checkpoint" }

func (p *CheckpointProvider) Methods() map[string]interpreter.Value {
	return map[string]interpreter.Value{
		"save": &interpreter.BuiltinVal{Name: "Checkpoint.save", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 2 {
				return nil, fmt.Errorf("Checkpoint.save() takes 2 arguments (path, value)")
			}
			path, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("Checkpoint.save() path must be String")
			}
			data, err := interpreter.SnapshotValue(args[1])
			if err != nil {
				return interpreter.MakeErrResult("checkpoint_unserializable", err.Error()), nil
			}
			// Atomic write: temp + rename, so a crash mid-write never leaves a
			// half-written checkpoint that would fail to restore.
			dir := filepath.Dir(path.V)
			tmp, err := os.CreateTemp(dir, ".ck-*")
			if err != nil {
				return interpreter.MakeErrResult("checkpoint_write_failed", err.Error()), nil
			}
			tmpName := tmp.Name()
			if _, err := tmp.Write(data); err != nil {
				_ = tmp.Close()
				_ = os.Remove(tmpName)
				return interpreter.MakeErrResult("checkpoint_write_failed", err.Error()), nil
			}
			if err := tmp.Close(); err != nil {
				_ = os.Remove(tmpName)
				return interpreter.MakeErrResult("checkpoint_write_failed", err.Error()), nil
			}
			if err := os.Rename(tmpName, path.V); err != nil {
				_ = os.Remove(tmpName)
				return interpreter.MakeErrResult("checkpoint_write_failed", err.Error()), nil
			}
			return interpreter.MakeOkResult(&interpreter.NilVal{}), nil
		}},
		"load": &interpreter.BuiltinVal{Name: "Checkpoint.load", Fn: func(args []interpreter.Value) (interpreter.Value, error) {
			if len(args) != 1 {
				return nil, fmt.Errorf("Checkpoint.load() takes 1 argument (path)")
			}
			path, ok := args[0].(*interpreter.StringVal)
			if !ok {
				return nil, fmt.Errorf("Checkpoint.load() path must be String")
			}
			data, err := os.ReadFile(path.V)
			if errors.Is(err, fs.ErrNotExist) {
				return interpreter.MakeOkResult(optionNone()), nil // no checkpoint yet → fresh start
			}
			if err != nil {
				return interpreter.MakeErrResult("checkpoint_read_failed", err.Error()), nil
			}
			val, err := interpreter.RestoreValue(data)
			if err != nil {
				return interpreter.MakeErrResult("checkpoint_corrupt", err.Error()), nil
			}
			return interpreter.MakeOkResult(optionSome(val)), nil
		}},
	}
}

func optionSome(v interpreter.Value) interpreter.Value {
	return &interpreter.EnumVal{TypeName: "Option", Variant: "Some", Fields: map[string]interpreter.Value{"value": v}}
}

func optionNone() interpreter.Value {
	return &interpreter.EnumVal{TypeName: "Option", Variant: "None"}
}
