package sshkeys

import "testing"

// Expected values come from phpseclib (Pterodactyl 1.15) for the same keys.
func TestParseMatchesPhpseclib(t *testing.T) {
	cases := []struct{ key, pem, fp string }{
		{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIEX7dU9J2f7u5A1Mdznm8CmlL7Ws2FDU+jGKOxwYC6q6 me@host", "-----BEGIN PUBLIC KEY-----\r\nMCowBQYDK2VwAyEARft1T0nZ/u7kDUx3OebwKaUvtazYUNT6MYo7HBgLqro=\r\n-----END PUBLIC KEY-----", "nP7dXWvojCR5V7CkrLjhavJMSd3LWTij13+80X3dS4c"},
		{"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQCjAPwtVtFR9hBbPrGpSQKgO9uKElYmL14m09ahkx91uMHgYdz79hR8NtB7rDQVF5doUJq8OfG8SAx635sdacqBFA+YKo5WXkEawM4qIFwWdZImIDLh5DnbFllVJeh/9wcXs1ahyuV8R1cWqU9ttE1LpT2zbnqCDxm2/0eiERXtS0jlg0H7Jk8QqYx5dKcyzqqO69Kecn+Wq7dmJJtyA/emYDQzuK0Ekn1YZeKiStr2XK3Vo1Q+FXyz+byaSFQnR/S8VRvtheY2FSyebO4f7OGIRwsdDpup1ujVyDd9T2nl9VcveFVutZ2H5C9dhTm6GAMxS9oO1XBVGPLopktSuXiZ", "", "fXszLO+n3tiIr5zrWRe8CtckhFlLKRqCyXEoL9//Nxw"},
	}
	for _, c := range cases {
		k, err := Parse(c.key)
		if err != nil {
			t.Fatal(err)
		}
		if k.Fingerprint != c.fp || (c.pem != "" && k.PEM != c.pem) {
			t.Errorf("got %q %q", k.PEM, k.Fingerprint)
		}
	}
}

func TestRejects(t *testing.T) {
	if _, err := Parse("ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQDH5EYbUIsY/wtANcwPXl4OcX3Z36ZmBhgi1i7QGnqQ4svVyA3EmWJFKG64vr4F+leRAoFbNpmFzgt5AFxc7oeXUZSRKD/6+YRMrMMDKCqhhm2/e6pcutMV5vRmP4Mg4f/L6A2qs4YAZpP2ouNgFiqlE8JEeRrw/0qY6ajtX5NT/Q=="); err != ErrRSATooShort {
		t.Errorf("1024-bit RSA: %v", err)
	}
	for _, v := range []string{"", "hello", "ssh-rsa AAAAnotbase64"} {
		if _, err := Parse(v); err != ErrInvalid {
			t.Errorf("%q: %v", v, err)
		}
	}
}
