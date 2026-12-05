import { HttpClient } from '@angular/common/http';
import { Injectable } from '@angular/core';
import { Observable } from 'rxjs';
import {
  ACLSyncResponse,
  BulkAddMembersToResourceRequest,
  DeviceUIDRequest,
  FixDeviceAction,
  FixDeviceResponse,
  RegisterResourceRequest,
  RemoveMemberResourceRequest,
  RemoveResourceRequest,
  ResourceResponse,
  UpdateResourceRequest,
} from '../types/resource.types';

@Injectable({
  providedIn: 'root',
})
export class ResourceService {
  private readonly _resourceUrlSegment: string = '/api/resource';
  constructor(private readonly http: HttpClient) {}

  getResources(): Observable<ResourceResponse[]> {
    return this.http.get<ResourceResponse[]>(this._resourceUrlSegment);
  }

  deleteResource(request: RemoveResourceRequest): Observable<void> {
    return this.http.request<void>('DELETE', this._resourceUrlSegment, {
      body: request,
    });
  }

  updateResource(request: UpdateResourceRequest): Observable<void> {
    return this.http.put<void>(this._resourceUrlSegment, request);
  }

  registerResource(request: RegisterResourceRequest): Observable<void> {
    return this.http.post<void>(
      this._resourceUrlSegment + '/register',
      request
    );
  }

  updateACLs(): Observable<void> {
    return this.http.post<void>(this._resourceUrlSegment + '/updateacls', {});
  }

  removeACLs(): Observable<void> {
    return this.http.delete<void>(this._resourceUrlSegment + '/deleteacls');
  }

  bulkAddMembersToResource(
    request: BulkAddMembersToResourceRequest
  ): Observable<void> {
    return this.http.post<void>(
      this._resourceUrlSegment + '/member/bulk',
      request
    );
  }

  removeMemberFromResource(
    request: RemoveMemberResourceRequest
  ): Observable<void> {
    return this.http.request<void>(
      'DELETE',
      this._resourceUrlSegment + '/member',
      {
        body: request,
      }
    );
  }

  getACLSync(name: string): Observable<ACLSyncResponse> {
    return this.http.get<ACLSyncResponse>(this.aclSyncUrl(name));
  }

  fetchDeviceUIDs(name: string): Observable<void> {
    return this.http.post<void>(this.aclSyncUrl(name) + '/fetch', {});
  }

  addDeviceUID(name: string, request: DeviceUIDRequest): Observable<void> {
    return this.http.post<void>(this.aclSyncUrl(name) + '/uid', request);
  }

  removeDeviceUID(name: string, request: DeviceUIDRequest): Observable<void> {
    return this.http.request<void>('DELETE', this.aclSyncUrl(name) + '/uid', {
      body: request,
    });
  }

  fixDevice(
    name: string,
    action: FixDeviceAction
  ): Observable<FixDeviceResponse> {
    return this.http.post<FixDeviceResponse>(
      `${this.aclSyncUrl(name)}/fix/${action}`,
      {}
    );
  }

  openResource(name: string): Observable<void> {
    return this.http.post<void>(this._resourceUrlSegment + '/open', { name });
  }

  private aclSyncUrl(name: string): string {
    return `${this._resourceUrlSegment}/${encodeURIComponent(name)}/aclsync`;
  }
}
