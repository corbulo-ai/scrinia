package main

import "fmt"

func top() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	a()
	return nil
}

func a() { b() }

func b() { c() }

func c() { panic("deep") }

func main() { fmt.Println(top()) }
