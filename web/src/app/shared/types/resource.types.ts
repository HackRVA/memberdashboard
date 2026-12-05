export type RegisterResourceRequest = {
  address: string;
  name: string;
  isDefault: boolean;
};

export type RemoveResourceRequest = {
  id: string;
};

export type ResourceResponse = {
  address: string;
  id: string;
  name: string;
  isDefault: boolean;
  lastHeartBeat: string;
};

export type UpdateResourceRequest = Pick<
  ResourceResponse,
  'address' | 'id' | 'name' | 'isDefault'
>;

export type BulkAddMembersToResourceRequest = {
  emails: string[];
  resourceID: string;
};

export type RemoveMemberResourceRequest = {
  email: string;
  resourceID: string;
};

export type ACLSyncStatus = 'inSync' | 'missing' | 'extra' | 'unchecked';

// why a fob is on the device but not expected
export type ACLSyncExtraReason = 'inactive' | 'noAccess' | 'unknown';

export type ACLSyncEntry = {
  uid: string;
  name: string;
  status: ACLSyncStatus;
  reason?: ACLSyncExtraReason;
};

export type ACLSyncResponse = {
  name: string;
  lastHeartBeat: string;
  deviceHash: string;
  deviceUserCount: number;
  expectedHash: string;
  expectedUserCount: number;
  hashMatch: boolean;
  deviceListFetched: boolean;
  deviceListUpdated: string;
  entries: ACLSyncEntry[];
};

export type DeviceUIDRequest = {
  uid: string;
  name?: string;
};

export type FixDeviceAction = 'addMissing' | 'removeExtra';

export type FixDeviceResponse = {
  count: number;
  seconds: number;
};
