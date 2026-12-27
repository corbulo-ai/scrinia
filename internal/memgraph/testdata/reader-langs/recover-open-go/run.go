package recoveropen

import "fmt"

// Doer is exported: code outside the repository may hand Run an implementation of its own.
type Doer interface{ Do() }

type A struct{}

func (A) Do() { panic("a") }

func Run(d Doer) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	d.Do()
	return nil
}

// Safe recovers above a call of a known callable only.
func Safe() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	A{}.Do()
	return nil
}

// Deep recovers above via, which calls d.Do through the open interface: the open set is one call below.
func Deep(d Doer) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	via(d)
	return nil
}

func via(d Doer) { d.Do() }
