package main

import (
	"context"
)

func init() {}

func main() {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()

}
