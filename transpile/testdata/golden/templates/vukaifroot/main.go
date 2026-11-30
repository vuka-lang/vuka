package main

import (
	"context"
	"fmt"
	"os"
)

func main() {
	for _, n := range []Notice{{Shown: true, Text: "saved"}, {}} {
		n.Render(context.Background(), os.Stdout)
		fmt.Println()
	}
}
