package main

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

func lanServer(t *testing.T) (*hilink, *rsa.PrivateKey, *string, *string) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	last, enc := new(string), new(string)
	net := func(i, on int, name string) string {
		return fmt.Sprintf("<Ssid><Index>%d</Index><WifiEnable>%d</WifiEnable><WifiSsid>%s</WifiSsid><WifiMac></WifiMac><WifiBroadcast>0</WifiBroadcast><WifiIsolate>0</WifiIsolate><WifiAuthmode>WPA2-PSK</WifiAuthmode><WifiWpaencryptionmodes>AES</WifiWpaencryptionmodes><WifiWepKey1>k</WifiWepKey1><WifiWep128Key1>k</WifiWep128Key1><WifiWpapsk>oldsecret</WifiWpapsk><MixWifiWpapsk>oldsecret</MixWifiWpapsk></Ssid>", i, on, name)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("__RequestVerificationToken", "t")
		x := "<response>OK</response>"
		if r.Method == "POST" {
			*last, *enc = string(b), r.Header.Get("part_encrypt_transmit")
		} else if strings.HasSuffix(r.URL.Path, "dhcp/settings") {
			x = "<response><DhcpIPAddress>192.168.8.1</DhcpIPAddress><DhcpLanNetmask>255.255.255.0</DhcpLanNetmask><DhcpStatus>1</DhcpStatus><DhcpStartIPAddress>192.168.8.100</DhcpStartIPAddress><DhcpEndIPAddress>192.168.8.200</DhcpEndIPAddress><DhcpLeaseTime>86400</DhcpLeaseTime><DnsStatus>1</DnsStatus><PrimaryDns>192.168.8.1</PrimaryDns><SecondaryDns>192.168.8.1</SecondaryDns><ShowDnsSetting>0</ShowDnsSetting></response>"
		} else if strings.HasSuffix(r.URL.Path, "publickey") {
			x = fmt.Sprintf("<response><encpubkeyn>%x</encpubkeyn><encpubkeye>010001</encpubkeye></response>", key.N)
		} else {
			x = "<response><Ssids>" + net(0, 1, "Home") + net(1, 0, "Home-1") + "</Ssids></response>"
		}
		io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>`+x)
	}))
	t.Cleanup(s.Close)
	d := t.TempDir()
	hlURL, hlSess, hlHost, wifiSet = s.URL, filepath.Join(d, "s"), "", filepath.Join(d, "w")
	return &hilink{Cookie: "a=b", Tokens: strings.Split(strings.Repeat("t ", 99), " ")}, key, last, enc
}

func vals(s string) url.Values { v, _ := url.ParseQuery(s); return v }

func TestDhcp(t *testing.T) {
	h, _, last, _ := lanServer(t)
	m, err := dhcpMain(h, "dhcp", nil)
	if err != nil || m["from"] != 100 || m["to"] != 200 || m["on"] != true || len(m["dns"].([]string)) != 0 {
		t.Fatal(m, err)
	}
	for _, s := range []string{"on=1&from=0&to=9&lease=86400", "on=1&from=50&to=40&lease=86400", "on=1&from=1&to=20&lease=86400", "on=1&from=2&to=255&lease=86400", "on=1&from=2&to=20&lease=60", "on=1&from=2&to=20&lease=86400&dns1=ya.ru", "on=1&from=2&to=20&lease=86400&dns1=::1", "on=1&from=a&to=20&lease=86400"} {
		if _, err := dhcpMain(h, "dhcpset", vals(s)); err == nil || *last != "" {
			t.Error("принято: " + s)
		}
	}
	if _, err := dhcpMain(h, "dhcpset", vals("on=1&from=20&to=90&lease=172800&dns2=1.1.1.1")); err != nil {
		t.Fatal(err)
	}
	want := "<request><DhcpIPAddress>192.168.8.1</DhcpIPAddress><DhcpLanNetmask>255.255.255.0</DhcpLanNetmask><DhcpStatus>1</DhcpStatus><DhcpStartIPAddress>192.168.8.20</DhcpStartIPAddress><DhcpEndIPAddress>192.168.8.90</DhcpEndIPAddress><DhcpLeaseTime>172800</DhcpLeaseTime><DnsStatus>0</DnsStatus><PrimaryDns>1.1.1.1</PrimaryDns><SecondaryDns></SecondaryDns><ShowDnsSetting>1</ShowDnsSetting></request>"
	if !strings.HasSuffix(*last, want) {
		t.Error(*last)
	}
	if _, err := dhcpMain(h, "dhcpset", vals("on=0")); err != nil || !strings.Contains(*last, "<DhcpStatus>0<") || !strings.Contains(*last, ">192.168.8.200<") {
		t.Error(err, *last)
	}
}

func TestWifi(t *testing.T) {
	h, key, last, enc := lanServer(t)
	m, err := wifiMain(h, "wifi", nil)
	if err != nil || len(m["list"].([]any)) != 2 || strings.Contains(fmt.Sprint(m), "oldsecret") {
		t.Fatal(m, err)
	}
	for _, s := range []string{"id=5&name=x&auth=OPEN", "id=0&on=1&name=Дом&auth=WPA2-PSK", "id=0&on=1&name=Home-1&auth=WPA2-PSK", "id=0&on=1&name=&auth=WPA2-PSK", "id=0&on=1&name=a&auth=WPA2-PSK&pass=short",
		"id=0&on=1&name=a&auth=WPA2-PSK&pass=with%26amp12", "id=0&on=1&name=a&auth=WPA2-PSK&pass=+space1234", "id=0&on=1&name=a&auth=WEP", "id=1&on=1&name=Guest&auth=WPA2-PSK"} {
		if _, err := wifiMain(h, "wifiset", vals(s)); err == nil || *last != "" {
			t.Error("принято: " + s)
		}
	}
	// имя без пароля: пароли не отправляются вовсе
	if _, err := wifiMain(h, "wifiset", vals("id=0&on=1&name=New&auth=WPA2-PSK&hide=1")); err != nil || *enc != "" || strings.Contains(*last, "sk>") || strings.Contains(*last, "Wep") ||
		!strings.Contains(*last, "<request><Ssids><Ssid><Index>0</Index><WifiEnable>1</WifiEnable><WifiSsid>New</WifiSsid><WifiMac></WifiMac><WifiBroadcast>1</WifiBroadcast>") || !strings.HasSuffix(*last, "</Ssids><WifiRestart>1</WifiRestart></request>") {
		t.Error(err, *enc, *last)
	}
	if _, err := wifiMain(h, "wifiset", vals("id=1&on=1&name=Guest&auth=WPA/WPA2-PSK&pass=pa%24s-1234&iso=1")); err != nil || *enc != "WifiWpapsk," {
		t.Fatal(err, *enc)
	}
	_, x, _ := strings.Cut(*last, "<WifiWpapsk>")
	x, _, _ = strings.Cut(x, "<")
	c, _ := hex.DecodeString(x)
	p, err := rsa.DecryptPKCS1v15(nil, key, c)
	if q, _ := base64.StdEncoding.DecodeString(string(p)); err != nil || string(q) != "pa$s-1234" || strings.Count(*last, "WifiWpapsk>") != 2 || !strings.Contains(*last, "MIX") || h.Enc != "" {
		t.Error(err, string(q), *last)
	}
	*last = ""
	if _, err := wifiMain(h, "wifioff", vals("ids=1 2")); err != nil || *last != "" {
		t.Error("выключать нечего, а запрос ушёл", err)
	}
	// пароль уже задан здесь: выключенную сеть можно включить без него
	if _, err := wifiMain(h, "wifiset", vals("id=1&on=1&name=Guest&auth=WPA2-PSK")); err != nil {
		t.Error(err)
	}
}
