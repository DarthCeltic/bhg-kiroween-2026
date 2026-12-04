//go:build !windows

package windowscredentialstore

func protectCurrentServiceUser([]byte, []byte) ([]byte, error) {
	return nil, ErrUnavailable
}

func unprotectCurrentServiceUser([]byte, []byte) ([]byte, error) {
	return nil, ErrUnavailable
}
