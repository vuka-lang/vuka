package main

import (
	"context"
	"fmt"

	ui "vukatest.local/stateui"
)

func main() {
	o := &Orders{Lines: []Line{{ID: 7, Name: "pen"}}, Tasks: []Task{{Meta: Meta{ID: 3}}}, Groups: []Group{{ID: 1, Lines: []Line{{ID: 2}}}}, Tags: []Tag{{Name: "new"}}}
	html, err := ui.String(context.Background(), o)
	fmt.Println(html, err)
}
