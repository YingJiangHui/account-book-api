package voucher

import "testing"

func TestObjectKey(t *testing.T) {
	if ObjectKey("user1", "v1") != "user1/v1" {
		t.Fatal(ObjectKey("user1", "v1"))
	}
}
