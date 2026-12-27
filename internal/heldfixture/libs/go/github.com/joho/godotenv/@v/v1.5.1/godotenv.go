// Declarations of github.com/joho/godotenv at v1.5.1 (declarations only, no body).

package godotenv

import (
	p0 "io"
)

func Exec(filenames []string, cmd string, cmdArgs []string, overload bool) error
func Load(filenames ...string) (err error)
func Marshal(envMap map[string]string) (string, error)
func Overload(filenames ...string) (err error)
func Parse(r p0.Reader) (map[string]string, error)
func Read(filenames ...string) (envMap map[string]string, err error)
func Unmarshal(str string) (envMap map[string]string, err error)
func UnmarshalBytes(src []byte) (map[string]string, error)
func Write(envMap map[string]string, filename string) error
