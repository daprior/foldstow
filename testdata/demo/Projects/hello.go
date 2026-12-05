// Command hello prints a greeting in Danish and English.
package main

import (
	"fmt"
	"os"
	"time"
)

func greeting(hour int) string {
	switch {
	case hour < 10:
		return "Godmorgen"
	case hour < 18:
		return "Goddag"
	default:
		return "Godaften"
	}
}

func main() {
	name := "verden"
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	fmt.Printf("%s, %s! (Hello, %s!)\n", greeting(time.Now().Hour()), name, name)
}
