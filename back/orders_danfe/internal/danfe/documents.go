package danfe

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/s3"
)

type DocumentStore interface {
	Put(context.Context, string, []byte, string) error
	URL(string) (string, error)
}
type S3Documents struct {
	Client *s3.S3
	Bucket string
}

func (d S3Documents) Put(ctx context.Context, k string, b []byte, contentType string) error {
	_, e := d.Client.PutObjectWithContext(ctx, &s3.PutObjectInput{Bucket: aws.String(d.Bucket), Key: aws.String(k), Body: bytes.NewReader(b), ContentType: aws.String(contentType), ServerSideEncryption: aws.String("AES256")})
	return e
}
func (d S3Documents) URL(k string) (string, error) {
	r, _ := d.Client.GetObjectRequest(&s3.GetObjectInput{Bucket: aws.String(d.Bucket), Key: aws.String(k), ResponseContentDisposition: aws.String("attachment")})
	return r.Presign(5 * time.Minute)
}
func (s Service) AttachPDF(ctx context.Context, key string, req ImportRequest, user string) (Record, error) {
	if s.Documents == nil {
		return nil, fmt.Errorf("armazenamento de documentos não configurado")
	}
	b, e := payload(req)
	if e != nil {
		return nil, e
	}
	if !bytes.HasPrefix(b, []byte("%PDF-")) {
		return nil, fmt.Errorf("selecione um arquivo PDF válido")
	}
	h, e := s.DB.Get(ctx, s.Invoices, "NFE#"+key, "META")
	if e != nil {
		return nil, e
	}
	if h == nil || str(h, "status") != "complete" {
		return nil, fmt.Errorf("importe o XML da nota antes de anexar o PDF")
	}
	k := "notes/" + key + "/" + digest(b) + ".pdf"
	if e = s.Documents.Put(ctx, k, b, "application/pdf"); e != nil {
		return nil, e
	}
	h["pdf_key"] = k
	h["pdf_filename"] = req.Filename
	h["updated_by"] = user
	h["updated_at"] = now()
	oldRevision := revision(h)
	h["revision"] = oldRevision + 1
	if e = s.DB.Atomic(ctx, []Change{{Table: s.Invoices, Item: h, Revision: oldRevision}}); e != nil {
		return nil, e
	}
	return Record{"attached": true}, nil
}
func (s Service) DocumentURL(ctx context.Context, key, kind string) (Record, error) {
	if kind != "xml" && kind != "pdf" {
		return nil, fmt.Errorf("tipo deve ser xml ou pdf")
	}
	if s.Documents == nil {
		return nil, fmt.Errorf("armazenamento não configurado")
	}
	h, e := s.DB.Get(ctx, s.Invoices, "NFE#"+key, "META")
	if e != nil {
		return nil, e
	}
	if h == nil || str(h, "status") != "complete" {
		return nil, fmt.Errorf("nota não encontrada")
	}
	k := str(h, kind+"_key")
	if k == "" {
		return nil, fmt.Errorf("documento não anexado")
	}
	url, e := s.Documents.URL(k)
	return Record{"url": url, "expires_in": 300}, e
}
