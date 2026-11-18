// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

// Package integration exposes a machine-only API. No session, repository token or
// browser cookie authorizes these endpoints; every request has a signed identity.
package integration

import (
 "encoding/json"
 "io"
 "net/http"
 "strconv"
 "time"

 "gitea.dev/modules/web"
 api "gitea.dev/modules/structs"
 odm_service "gitea.dev/services/odm"

 "github.com/go-chi/chi/v5"
)

func writeJSON(w http.ResponseWriter,status int,v any) {
 w.Header().Set("Content-Type","application/json; charset=utf-8");w.Header().Set("Cache-Control","no-store");w.Header().Set("X-Content-Type-Options","nosniff");w.WriteHeader(status);_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter,err error) {status,payload:=odm_service.PortalErrorStatus(err);writeJSON(w,status,payload)}
func signed(handler http.HandlerFunc) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request) {cleanup,err:=odm_service.VerifyPortalRequest(r);if err!=nil{fail(w,err);return};defer cleanup();handler(w,r)}
}
func decodeEvent(r *http.Request) (*api.PortalEvent,error) {
 var event api.PortalEvent;decoder:=json.NewDecoder(io.LimitReader(r.Body,1<<20));decoder.DisallowUnknownFields()
 if err:=decoder.Decode(&event);err!=nil{return nil,&odm_service.PortalError{Status:400,Code:"invalid_json",Message:"消息JSON格式无效或含不支持的字段"}}
 if err:=decoder.Decode(new(any));err!=io.EOF{return nil,&odm_service.PortalError{Status:400,Code:"invalid_json",Message:"请求只能包含一个JSON事件"}};return &event,nil
}
func categories(w http.ResponseWriter,r *http.Request) {
 categories,err:=odm_service.PortalCategories(r.Context(),true);if err!=nil{fail(w,err);return}
 result:=api.PortalCategoryList{SchemaVersion:"1.1",Categories:make([]api.PortalCategory,0)}
 // The version is a content hash, so changing ordering or confirmation requirements
 // invalidates the cache even when wall-clock timestamps have equal precision.
 for _,c:=range categories {result.Categories=append(result.Categories,api.PortalCategory{Code:c.Code,Name:c.Name,Description:c.Description,SortOrder:c.SortOrder,Enabled:c.Enabled,RequiresAck:c.RequiresAck})}
 data,_:=json.Marshal(result.Categories);result.Version=odm_service.PortalBodyDigest(data);writeJSON(w,200,result)
}
func receive(w http.ResponseWriter,r *http.Request) {
 event,err:=decodeEvent(r);if err!=nil{fail(w,err);return}
 expected:="message.created";if chi.URLParam(r,"kind")=="ack"{expected="message.acknowledged"}
 if event.EventType!=expected {fail(w,&odm_service.PortalError{Status:422,Code:"event_type_mismatch",Message:"事件类型与接口不一致"});return}
 record,err:=odm_service.ReceivePortalEvent(r.Context(),event);if err!=nil{fail(w,err);return};status:=202;if record.State=="processed"{status=200};writeJSON(w,status,odm_service.PortalResult(r.Context(),record))
}
func receiveAck(w http.ResponseWriter,r *http.Request) {
 event,err:=decodeEvent(r);if err!=nil{fail(w,err);return};if event.EventType!="message.acknowledged"{fail(w,&odm_service.PortalError{Status:422,Code:"event_type_mismatch",Message:"此接口只接受客户确认回执"});return}
 record,err:=odm_service.ReceivePortalEvent(r.Context(),event);if err!=nil{fail(w,err);return};status:=202;if record.State=="processed"{status=200};writeJSON(w,status,odm_service.PortalResult(r.Context(),record))
}
func message(w http.ResponseWriter,r *http.Request) {
 m,err:=odm_service.GetSharedPortalMessage(r.Context(),chi.URLParam(r,"message_id"),r.URL.Query().Get("customer_email"));if err!=nil{fail(w,err);return}
 wire,err:=odm_service.WireProjectMessage(r.Context(),m);if err!=nil{fail(w,err);return};writeJSON(w,200,wire)
}
func messages(w http.ResponseWriter,r *http.Request) {
 cursor:=int64(0);var err error;if value:=r.URL.Query().Get("cursor");value!="" {cursor,err=strconv.ParseInt(value,10,64);if err!=nil||cursor<0{fail(w,&odm_service.PortalError{Status:400,Code:"invalid_cursor",Message:"分页游标无效"});return}}
 q:=r.URL.Query();result,err:=odm_service.ListSharedPortalMessages(r.Context(),q.Get("requirement_id"),q.Get("requirement_no"),q.Get("customer_email"),cursor);if err!=nil{fail(w,err);return};writeJSON(w,200,result)
}
func event(w http.ResponseWriter,r *http.Request) {
 e,err:=odm_service.GetPortalExchangeResult(r.Context(),chi.URLParam(r,"event_id"),r.URL.Query().Get("customer_email"));if err!=nil{fail(w,err);return};writeJSON(w,200,odm_service.PortalResult(r.Context(),e))
}
func upload(w http.ResponseWriter,r *http.Request) {
 q:=r.URL.Query();a,err:=odm_service.PreuploadPortalAttachment(r.Context(),q.Get("message_id"),q.Get("requirement_id"),q.Get("requirement_no"),q.Get("customer_email"),q.Get("attachment_id"),q.Get("filename"),r.Body);if err!=nil{fail(w,err);return}
 writeJSON(w,201,api.PortalAttachment{AttachmentID:a.AttachmentID,Filename:a.Filename,MimeType:a.MimeType,Size:a.ByteSize,SHA256:a.SHA256})
}
func download(w http.ResponseWriter,r *http.Request) {
 a,err:=odm_service.GetSharedMessageAttachment(r.Context(),chi.URLParam(r,"message_id"),chi.URLParam(r,"attachment_id"),r.URL.Query().Get("customer_email"));if err!=nil{fail(w,err);return}
 if err=odm_service.ServeProjectMessageAttachment(w,r,a);err!=nil{fail(w,err)}
}
func Routes() *web.Router {
 m:=web.NewRouter()
 m.Get("/health",signed(func(w http.ResponseWriter,_ *http.Request){writeJSON(w,200,struct{SchemaVersion string `json:"schema_version"`;Time time.Time `json:"time"`}{"1.1",time.Now().UTC()})}))
 m.Get("/message-categories",signed(categories))
 m.Post("/messages",signed(receive));m.Get("/messages",signed(messages))
 m.Post("/message-acks",signed(receiveAck))
 m.Get("/messages/{message_id}",signed(message))
 m.Get("/events/{event_id}",signed(event))
 m.Post("/attachments",signed(upload))
 m.Get("/messages/{message_id}/attachments/{attachment_id}",signed(download))
 return m
}
