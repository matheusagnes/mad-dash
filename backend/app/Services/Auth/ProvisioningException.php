<?php

namespace App\Services\Auth;

use RuntimeException;

/**
 * A provisioning request the directory is not allowed to make — today that is
 * exactly one thing: removing the last live owner of an organization.
 *
 * SCIM turns it into a `mutability` error; the SAML flow turns it into the
 * same opaque `sso.failed` as everything else.
 */
class ProvisioningException extends RuntimeException {}
