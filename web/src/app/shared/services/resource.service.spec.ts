import { TestBed } from '@angular/core/testing';
import { HttpClient } from '@angular/common/http';
import { of } from 'rxjs';
import { ResourceService } from './resource.service';
import { SharedSpies } from '../testings';

describe('ResourceService', () => {
  let service: ResourceService;
  let http: jasmine.SpyObj<HttpClient>;
  const resourceUrlSegment: string = '/api/resource';

  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        { provide: HttpClient, useValue: SharedSpies.createHttpClientSpy() },
      ],
    });
    service = TestBed.inject(ResourceService);
    http = TestBed.inject(HttpClient) as jasmine.SpyObj<HttpClient>;
  });

  it('should be created', () => {
    expect(service).toBeTruthy();
  });

  it('should update ACLs', () => {
    // ARRANGE
    http.post.and.returnValue(of(null));

    // ACT
    service.updateACLs().subscribe();

    // ASSERT
    expect(http.post).toHaveBeenCalledWith(
      `${resourceUrlSegment}/updateacls`,
      {}
    );
  });

  it('should remove ACLs', () => {
    // ARRANGE
    http.delete.and.returnValue(of(null));

    // ACT
    service.removeACLs().subscribe();

    // ASSERT
    expect(http.delete).toHaveBeenCalledWith(
      `${resourceUrlSegment}/deleteacls`
    );
  });

  it('should get ACL sync for a resource', () => {
    // ARRANGE
    http.get.and.returnValue(of(null));

    // ACT
    service.getACLSync('front door').subscribe();

    // ASSERT
    expect(http.get).toHaveBeenCalledWith(
      `${resourceUrlSegment}/front%20door/aclsync`
    );
  });

  it('should ask a resource for its device UIDs', () => {
    // ARRANGE
    http.post.and.returnValue(of(null));

    // ACT
    service.fetchDeviceUIDs('frontdoor').subscribe();

    // ASSERT
    expect(http.post).toHaveBeenCalledWith(
      `${resourceUrlSegment}/frontdoor/aclsync/fetch`,
      {}
    );
  });

  it('should add a UID to a device', () => {
    // ARRANGE
    http.post.and.returnValue(of(null));

    // ACT
    service
      .addDeviceUID('frontdoor', { uid: 'AAAA', name: 'Ada' })
      .subscribe();

    // ASSERT
    expect(http.post).toHaveBeenCalledWith(
      `${resourceUrlSegment}/frontdoor/aclsync/uid`,
      { uid: 'AAAA', name: 'Ada' }
    );
  });

  it('should fix all missing fobs on a device', () => {
    // ARRANGE
    http.post.and.returnValue(of(null));

    // ACT
    service.fixDevice('frontdoor', 'addMissing').subscribe();

    // ASSERT
    expect(http.post).toHaveBeenCalledWith(
      `${resourceUrlSegment}/frontdoor/aclsync/fix/addMissing`,
      {}
    );
  });

  it('should open a resource by name', () => {
    // ARRANGE
    http.post.and.returnValue(of(null));

    // ACT
    service.openResource('Stronghold').subscribe();

    // ASSERT
    expect(http.post).toHaveBeenCalledWith(`${resourceUrlSegment}/open`, {
      name: 'Stronghold',
    });
  });
});
