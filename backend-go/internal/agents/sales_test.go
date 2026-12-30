package agents

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestSalesWebhookSignature(t *testing.T) {
	body:=[]byte(`{"object":"page"}`)
	mac:=hmac.New(sha256.New,[]byte("test-secret"))
	mac.Write(body)
	header:="sha256="+hex.EncodeToString(mac.Sum(nil))
	if !VerifySalesWebhook("test-secret",header,body) {t.Fatal("valid signature rejected")}
	for _,sig:=range []string{"","sha1=abc","sha256="+strings.Repeat("0",64),header+"0"} {
		if VerifySalesWebhook("test-secret",sig,body) {t.Fatal("accepted invalid signature")}
	}
	if VerifySalesWebhook("other",header,body) || VerifySalesWebhook("test-secret",header,append(body,' ')) {t.Fatal("accepted tampered signature")}
}
func TestSalesWindow(t *testing.T) {
	now:=time.Now()
	if !SalesWindow(now,now.Add(-time.Hour)) || SalesWindow(now,now.Add(-24*time.Hour)) || SalesWindow(now,now.Add(time.Second)) || SalesWindow(now,time.Time{}) {t.Fatal("invalid time window")}
}
func TestRankSales(t *testing.T) {
	items:=[]SalesMatch{{1,"Áo khoác bomber","BM-18"},{2,"Giày chạy bộ","SH-01"},{3,"Túi xách","TX"}}
	ids:=RankSales("cho hoi ao khoac bomber con size L khong",items)
	if len(ids)!=1 || ids[0]!=1 {t.Fatalf("wrong candidate: %v",ids)}
	ids=RankSales("BM-18",items)
	if len(ids)!=1 || ids[0]!=1 {t.Fatalf("wrong SKU match: %v",ids)}
	if ids=RankSales("bao gia cho minh",items);len(ids)!=0 {t.Fatalf("unrelated match: %v",ids)}
}
func TestSalesPrivacyAndSchema(t *testing.T) {
	for _,text:=range []string{"địa chỉ 12 phố test","số tài khoản 123456789","liên hệ abc@example.test","0987654321","https://example.test","stop","hoàn tiền"} {
		if SalesSensitive(text)=="" {t.Fatalf("sensitive input not detected: %s",text)}
	}
	if SalesSensitive("áo khoác bomber còn size L không?")!="" {t.Fatal("ordinary query treated as sensitive")}
	safe:=RedactSalesText("abc@example.test 0987654321 https://example.test")
	for _,part:=range []string{"abc@example.test","0987654321","https://example.test"} {if strings.Contains(safe,part) {t.Fatal("redaction failed")}}
	facts:=[]SalesFact{{ID:10,Name:"Áo khoác",Variants:[]SalesVariant{{ID:20,Title:"L",Price:350000,Available:true}},URL:"https://example.test/p"}}
	good:=`{"reply":"Dạ shop có thể hỗ trợ anh chị.","intent":"availability","lead_suggestion":"new","product_id":10,"variant_id":20,"handoff_reason":""}`
	if _,err:=DecodeSalesReply(good,facts);err!=nil {t.Fatal(err)}
	for _,bad:=range []string{good+"{}",strings.Replace(good,`"product_id":10`,`"product_id":999`,1),strings.Replace(good,`"variant_id":20`,`"variant_id":999`,1),
		strings.Replace(good,`"lead_suggestion":"new"`,`"lead_suggestion":"closed"`,1),strings.Replace(good,"Dạ shop có thể hỗ trợ anh chị.","https://example.test",1),
		strings.Replace(good,`"intent":`,`"extra":true,"intent":`,1)} {
		if _,err:=DecodeSalesReply(bad,facts);err==nil {t.Fatal("accepted invalid model response")}
	}
	_,prompt:=SalesPrompt("ao khoac",facts)
	if strings.Contains(prompt,"https://example.test") {t.Fatal("model should not be given the checkout URL")}
}
