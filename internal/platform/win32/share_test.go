package win32

import "testing"

func TestShareIIDs(t *testing.T) {
	class := func(name, iid string) string { return "rc(" + name + ";{" + iid + "})" }
	handler := func(sender, args string) string {
		return "pinterface({" + iidStrTypedEventHandler + "};" + sender + ";" + args + ")"
	}
	data := class(dataPackageRuntimeClass, iidStrDataPackage)
	for _, tc := range []struct{ what, signature, want string }{
		{"DataRequested", handler(class(transferManagerRuntimeClass, iidStrTransferManager), class(dataRequestedRuntimeClass, iidStrDataRequestedArgs)), iidStrDataRequestedHandler},
		{"ShareCompleted", handler(data, class(shareCompletedRuntimeClass, iidStrShareCompletedArgs)), iidStrShareCompletedHandler},
		{"ShareCanceled", handler(data, "cinterface(IInspectable)"), iidStrShareCanceledHandler},
	} {
		if got := pinterfaceIID(tc.signature); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.what, got, tc.want)
		}
	}
}
