package tools

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"math/big"
	"math/bits"
	"strings"
)

// SHA2-256SUMS.sig from the bundled 2026.12.12 release.
// Use the signed timestamp, never a version supplied by the update server.
const starterTime uint32 = 1797120954

// yt-dlp/yt-dlp public.key, AC0C BBE6 848D 6A87 3464 AF4E 57CF 6593 3B5A 7581.
// A change of key or signature format requires a reviewed GUI release.
func releaseKey() *rsa.PublicKey {
	n, _ := new(big.Int).SetString(
		"F4AC5F738C63C0B74B6196DE42D5E6F371C0155FB35BD6FF9EA908E4F961197531135428375803399E002B947766FDF66ACD480EFA9018AC1EB418A7A0EDF7D4"+
			"0DFF92D1714A11975E44B61E01AAAA2A14A26D56A50E3BCE04ECEDBB75BAD3B1CB113400A80EF04CFB88B765AA9A92FAD0D21CCABDBB2F1AA681D37798DBD9DA"+
			"22CEF9B3F49CA47F0BE3E013D1F8CADCB00DAD76CCCC7A3E66429D538E3AEE97644166754C71750F5F143A9DF4B701298D8B0CE712628D6C698D185A26561EDC"+
			"D5A19BB590ECE39D2E458EAFF204724B2260C7EE93711E6EECFCF9DABABA66405B4316BBA4B7EDA58439E9294986AFF23FDC81EA1FF5FEF673E84B8BA2A90E47"+
			"A5B941F012BEE167E96A2120EF92E7BEE38F7D920F298C976BFD00ED0A2333080EAC3F3CA334FE54290A92427E8A35D9EE01CD8E670169474A2BB7C320439823"+
			"ADCBC9CE905A41904E28057DF4945D61C308EF5A5CD84FDDE8EA15680632D094B2B6E4709916B9663BAB9011CBFD391DB48CDCAE0353D7AAB67C66895D5643C9"+
			"D7B88F49809411BE1E4F4E49F2E4BB71AB3726AAF58EF538C705BAECD7804F10EF5F717C4A2FF08505BCD70D2BEF02002B76AAA53289DC43FCA271395F2FAAB3"+
			"27C10A162A96D7840C4DD027E92BAE653A1D5C24E2227C284FB5A38EE14F28A76F7C7D463F86E7A9DCD39F32F10920C812D7F27CFB085FEF4623B26493FCD98D", 16)
	return &rsa.PublicKey{N: n, E: 65537}
}

type signedList struct{ Sums, Signature []byte }

// Accept only yt-dlp's binary OpenPGP v4 RSA/SHA-512 detached signature
// profile. Match the complete fixed framing, including issuer and subpacket
// order. Go's crypto/rsa performs signature verification.
func (m signedList) verify(key *rsa.PublicKey, asset string) (string, uint32) {
	p := m.Signature
	const fields = "\x04\x00\x01\x0a\x00\x1d\x16\x21\x04" +
		"\xac\x0c\xbb\xe6\x84\x8d\x6a\x87\x34\x64\xaf\x4e\x57\xcf\x65\x93\x3b\x5a\x75\x81\x05\x02"
	const issuer = "\x00\x0a\x09\x10\x57\xcf\x65\x93\x3b\x5a\x75\x81"
	if len(p) <= 54 || len(p) > 54+key.Size() || p[0] != 0x89 || int(binary.BigEndian.Uint16(p[1:])) != len(p)-3 ||
		string(p[3:34]) != fields || string(p[38:50]) != issuer || p[54] == 0 ||
		int(binary.BigEndian.Uint16(p[52:])) != 8*(len(p)-55)+bits.Len8(p[54]) {
		return "", 0
	}
	hash := sha512.New()
	hash.Write(m.Sums)
	hash.Write(p[3:38])                     // Hashed fields including the signature creation time.
	hash.Write([]byte{4, 255, 0, 0, 0, 35}) // V4 trailer and length of hashed fields.
	digest := hash.Sum(nil)
	sig := make([]byte, key.Size())
	copy(sig[len(sig)-(len(p)-54):], p[54:])
	if !bytes.Equal(p[50:52], digest[:2]) || rsa.VerifyPKCS1v15(key, crypto.SHA512, digest, sig) != nil {
		return "", 0
	}
	var sum string
	for line := range strings.SplitSeq(string(m.Sums), "\n") {
		h, name, _ := strings.Cut(line, "  ")
		if name != asset {
			continue
		}
		if _, err := hex.DecodeString(h); err != nil || len(h) != 64 || sum != "" {
			return "", 0
		}
		sum = h
	}
	return sum, binary.BigEndian.Uint32(p[34:38])
}
