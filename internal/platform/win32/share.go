package win32

// The pure half of the share sheet (share_windows.go): the runtime classes and
// the interface IDs, from the windows crate (windows-rs 0.62). TestShareIIDs
// derives those of the generic types.
const (
	transferManagerRuntimeClass = "Windows.ApplicationModel.DataTransfer.DataTransferManager"
	dataPackageRuntimeClass     = "Windows.ApplicationModel.DataTransfer.DataPackage"
	dataRequestedRuntimeClass   = "Windows.ApplicationModel.DataTransfer.DataRequestedEventArgs"
	shareCompletedRuntimeClass  = "Windows.ApplicationModel.DataTransfer.ShareCompletedEventArgs"
	uriRuntimeClass             = "Windows.Foundation.Uri"
	storageFileRuntimeClass     = "Windows.Storage.StorageFile"
	storageFolderRuntimeClass   = "Windows.Storage.StorageFolder"

	iidStrTransferManagerInterop = "3a3dcd6c-3eab-43dc-bcde-45671ce800c8" // IDataTransferManagerInterop
	iidStrTransferManager        = "a5caee9b-8708-49d1-8d36-67d25a8da00c" // IDataTransferManager
	iidStrDataRequestedArgs      = "cb8ba807-6ac5-43c9-8ac5-9ba232163182" // IDataRequestedEventArgs
	iidStrDataPackage            = "61ebf5c7-efea-4346-9554-981d7e198ffe" // IDataPackage
	iidStrDataPackage2           = "041c1fe9-2409-45e1-a538-4c53eeee04a7" // IDataPackage2
	iidStrDataPackage3           = "88f31f5d-787b-4d32-965a-a9838105a056" // IDataPackage3 (Windows 10 1703)
	iidStrDataPackage4           = "13a24ec8-9382-536f-852a-3045e1b29a3b" // IDataPackage4 (Windows 10 1809)
	iidStrShareCompletedArgs     = "4574c442-f913-4f60-9df7-cc4060ab1916" // IShareCompletedEventArgs
	iidStrUriFactory             = "44a9796f-723e-4fdf-a218-033e75b0c084" // IUriRuntimeClassFactory
	iidStrStorageItem            = "4207a996-ca2f-42f7-bde8-8b10457a7f30" // IStorageItem
	iidStrStorageFile            = "fa3f6186-4214-428c-a64c-14c9ac7315ea" // IStorageFile
	iidStrStorageFileStatics     = "5984c710-daf2-43c8-8bb4-a4d3eacfd03f" // IStorageFileStatics
	iidStrStorageFolder          = "72d1cb78-b3ef-4f75-a80b-6fd9dae2944b" // IStorageFolder
	iidStrStorageFolderStatics   = "08f327ff-85d5-48b9-aee9-28511e339f9f" // IStorageFolderStatics

	iidStrDataRequestedHandler  = "ec6f9cc8-46d0-5e0e-b4d2-7d7773ae37a0" // TypedEventHandler<DataTransferManager, DataRequestedEventArgs>
	iidStrShareCompletedHandler = "f8f7e24a-56fe-58df-bc15-2365aec03966" // TypedEventHandler<DataPackage, ShareCompletedEventArgs>
	iidStrShareCanceledHandler  = "c156b0c3-1cbc-5ca4-901c-62c5a8ca5cb5" // TypedEventHandler<DataPackage, IInspectable>

	iidStrStorageItems         = "bb8b8418-65d1-544b-b083-6d172f568c73" // IIterable<IStorageItem>
	iidStrStorageItemsIterator = "05b487c2-3830-5d3c-98da-25fa11542dbd" // IIterator<IStorageItem>
	iidStrFileOpenedHandler    = "e521c894-2c26-5946-9e61-2b5e188d01ed" // AsyncOperationCompletedHandler<StorageFile>
	iidStrFolderOpenedHandler  = "c211026e-9e63-5452-ba54-3a07d6a96874" // AsyncOperationCompletedHandler<StorageFolder>
)
