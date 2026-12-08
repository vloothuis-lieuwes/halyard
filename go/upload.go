package halyard

// UploadCap is the caps name of a client that uploads files for file
// inputs (spec 6.5.2, 11.1).
const UploadCap = "upload@1"

// UploadHeader is the header an upload request carries, with the value
// "1" (spec 11.1). A browser sends it cross-origin only after a CORS
// preflight.
const UploadHeader = "Halyard-Upload"

// UploadPart is the multipart part that holds the file (spec 11.1).
const UploadPart = "file"

// Upload is the answer to an upload (spec 11.1).
type Upload struct {
	ID string `json:"id"`
}
