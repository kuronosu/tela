package win32

import "testing"

func TestShareIIDs(t *testing.T) {
	class := func(name, iid string) string { return "rc(" + name + ";{" + iid + "})" }
	handler := func(sender, args string) string {
		return "pinterface({" + iidStrTypedEventHandler + "};" + sender + ";" + args + ")"
	}
	generic := func(iid, of string) string { return "pinterface({" + iid + "};" + of + ")" }
	const (
		iterable  = "faa585ea-6214-4217-afda-7f46de5869b3"
		iterator  = "6a79e863-4300-459a-9966-cbb660963ee1"
		completed = "fcdcf02c-e5d8-4478-915a-4d90b74b83a5" // AsyncOperationCompletedHandler
	)
	data := class(dataPackageRuntimeClass, iidStrDataPackage)
	for _, tc := range []struct{ what, signature, want string }{
		{"DataRequested", handler(class(transferManagerRuntimeClass, iidStrTransferManager), class(dataRequestedRuntimeClass, iidStrDataRequestedArgs)), iidStrDataRequestedHandler},
		{"ShareCompleted", handler(data, class(shareCompletedRuntimeClass, iidStrShareCompletedArgs)), iidStrShareCompletedHandler},
		{"ShareCanceled", handler(data, "cinterface(IInspectable)"), iidStrShareCanceledHandler},
		{"IIterable", generic(iterable, "{"+iidStrStorageItem+"}"), iidStrStorageItems},
		{"IIterator", generic(iterator, "{"+iidStrStorageItem+"}"), iidStrStorageItemsIterator},
		{"StorageFile", generic(completed, class(storageFileRuntimeClass, iidStrStorageFile)), iidStrFileOpenedHandler},
		{"StorageFolder", generic(completed, class(storageFolderRuntimeClass, iidStrStorageFolder)), iidStrFolderOpenedHandler},
	} {
		if got := pinterfaceIID(tc.signature); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.what, got, tc.want)
		}
	}
}
