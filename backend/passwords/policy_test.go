package passwords

import "testing"

func TestCommonPasswords(t *testing.T) {
	for _, password := range []string{
		"password", "Password1", "P@ssw0rd!", "password123", "senha123", "Senha@2026", "mudar123", "Flamengo10", "12345678", "87654321",
		"11111111", "abcabcabc", "senhasenha", "qwertyui", "1q2w3e4r", "1qaz2wsx", "abcdefgh", "!!!!!!!!", "20262026", "19902026", "contraseña1", "4dm1n1str4d0r",
	} {
		if !common(password) {
			t.Errorf("%q is accepted", password)
		}
	}
	for _, password := range []string{
		"correct horse", "mad-dash-demo", "local-monitoring-demo", "e2e-password-1", "Group-reader-2026!", "tarde de chuva", "kX9#vQ2p", "senha do cofre azul", "xícara-torta",
	} {
		if common(password) {
			t.Errorf("%q is refused", password)
		}
	}
}
