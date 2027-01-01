//go:build !windows

package ptyproc_test

import (
	"fmt"
	"io"
	"log"
	"os/exec"

	"github.com/WangYihang/Platypus/pkg/ssh/ptyproc"
)

func ExampleStart() {
	t, err := ptyproc.Start(exec.Command("sh", "-c", "stty size; exit 3"), ptyproc.Options{Cols: 80, Rows: 24})
	if err != nil {
		log.Fatal(err)
	}
	read := make(chan struct{})
	var shown []byte
	go func() {
		defer close(read)
		shown, _ = io.ReadAll(t) // an error is the end
	}()
	code, _ := t.Wait()
	_ = t.CloseAfterDrain(read)
	<-read
	fmt.Printf("%q, exit code %d\n", shown, code)
	// Output: "24 80\r\n", exit code 3
}
