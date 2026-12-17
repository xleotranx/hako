package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/fastschema/qjs"
)

// Bound concurrent VMs across apps, including the initial Wasm compilation.
var vmSlot = make(chan struct{}, 1)

func evaluate(ctx context.Context, body string, input Row) (raw []byte, err error) {
	if len(body) > 64<<10 {
		return nil, errors.New("script exceeds 64 KiB")
	}
	data, err := json.Marshal(input)
	if len(data) > 2*maxBytes+64 {
		return nil, errors.New("combined input and previous report exceed 4 MiB")
	}
	if err != nil {
		return nil, err
	}
	select {
	case vmSlot <- struct{}{}:
		defer func() { <-vmSlot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// An interrupted Wasm instance may trap during cleanup.
	defer func() {
		if problem := recover(); problem != nil {
			raw = nil
			err = fmt.Errorf("script stopped: %v", problem)
		}
		if ctx.Err() != nil {
			raw = nil
			err = context.Cause(ctx)
		}
	}()
	// QuickJS mounts its working directory. Never expose the host's working tree.
	dir, err := os.MkdirTemp("", "hako-js-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	vm, err := qjs.New(qjs.Option{Context: ctx, CloseOnContextDone: true, CWD: dir, MemoryLimit: 32 << 20, MaxStackSize: 512 << 10, Stdout: io.Discard, Stderr: io.Discard})
	if err != nil {
		return nil, err
	}
	defer vm.Close()
	// Compilation is a one-time cost. Charge only script evaluation to the deadline.
	deadline := time.AfterFunc(3*time.Second, func() { cancel(context.DeadlineExceeded) })
	defer deadline.Stop()
	quoted, _ := json.Marshal(string(data))
	code := "JSON.stringify((function({files,rows,previous,args}){\n" + body + "\n})(JSON.parse(" + string(quoted) + ")))"
	v, err := vm.Eval("report.js", qjs.Code(code))
	if err != nil {
		return nil, err
	}
	defer v.Free()
	raw = []byte(v.String())
	if len(raw) > maxBytes {
		return nil, errors.New("script output exceeds 2 MiB")
	}
	return raw, nil
}

func transform(ctx context.Context, body string, input Row) (Rows, error) {
	raw, err := evaluate(ctx, body, input)
	if err != nil {
		return nil, err
	}
	var rows Rows
	if json.Unmarshal(raw, &rows) != nil || rows == nil {
		return nil, errors.New("return an array of row objects")
	}
	_, err = columns(rows)
	return rows, err
}

// CheckScript tests a generated function without touching user resources.
func CheckScript(ctx context.Context, body string, schema []string) error {
	rows, err := transform(ctx, body, Row{"files": Rows{}, "rows": Rows{}, "previous": Rows{}, "args": Row{}})
	if err == nil && len(schema) > 0 {
		return validateTable(rows, schema)
	}
	if err != nil && len(err.Error()) > 400 {
		return errors.New("script failed validation")
	}
	return err
}
