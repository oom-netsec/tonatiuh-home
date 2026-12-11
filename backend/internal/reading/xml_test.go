package reading

import "testing"

func TestXMLDecoderLatin1(t *testing.T) {
	d := XMLDecoder([]byte("<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><a>Sal\xf3n</a>"))
	var s string
	if err := d.Decode(&s); err != nil || s != "Salón" {
		t.Fatal(s, err)
	}
	if err := XMLDecoder([]byte(`<?xml version="1.0" encoding="EBCDIC"?><a/>`)).Decode(&s); err == nil {
		t.Fatal("an encoding it doesn't know is an error")
	}
}
