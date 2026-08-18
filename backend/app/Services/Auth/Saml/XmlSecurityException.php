<?php

namespace App\Services\Auth\Saml;

use RuntimeException;

/**
 * Raised by the hardened XML layer and by every validation step of
 * SamlResponseValidator.
 *
 * The message is for the SERVER LOG and for the admin-only "test connection"
 * diagnostic — never for the browser being redirected. SamlController
 * collapses every one of these into the same `sso.failed`, because telling an
 * attacker which check rejected their assertion is the whole game.
 */
class XmlSecurityException extends RuntimeException {}
