// Package env holds the environment defaults shared by the maintenance commands.
package env

import "os"

// EnvOr returns the value of name, or fallback when the variable is unset or empty.
func EnvOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
