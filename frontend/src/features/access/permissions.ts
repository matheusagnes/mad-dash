export interface ResourcePermissions {
  canEdit: boolean;
  canManageAccess: boolean;
  /** What they may ask a connection by themselves, when it is less than their role allows. */
  queries?: 'none' | 'builder';
}
