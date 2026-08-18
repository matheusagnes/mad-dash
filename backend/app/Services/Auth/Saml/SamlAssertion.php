<?php

namespace App\Services\Auth\Saml;

use Illuminate\Support\Str;

/**
 * What a VALIDATED assertion actually said.
 *
 * Nothing constructs one of these except SamlResponseValidator, and it only
 * does so after every check has passed — so anything downstream (provisioning,
 * role mapping) can treat these fields as trusted without re-deriving why.
 */
class SamlAssertion
{
    /**
     * @param  array<string, list<string>>  $attributes
     * @param  list<string>  $signedElements  'Response' and/or 'Assertion' — for the admin diagnostic
     */
    public function __construct(
        public readonly string $id,
        public readonly string $issuer,
        public readonly ?string $nameId,
        public readonly ?string $nameIdFormat,
        public readonly ?string $sessionIndex,
        public readonly array $attributes,
        public readonly array $signedElements,
        public readonly bool $wasEncrypted,
    ) {}

    /** First value of an attribute, by exact name then by friendly name suffix. */
    public function attribute(string $name): ?string
    {
        $values = $this->attributeValues($name);

        return $values[0] ?? null;
    }

    /** @return list<string> */
    public function attributeValues(string $name): array
    {
        if (isset($this->attributes[$name])) {
            return $this->attributes[$name];
        }

        // IdPs disagree about whether they send the full claim URI or the
        // short friendly name; accept the short form when the mapping asked
        // for a URI (and vice versa) rather than making the admin guess.
        $short = Str::afterLast($name, '/');

        foreach ($this->attributes as $key => $values) {
            if ($key === $short || Str::afterLast($key, '/') === $short) {
                return $values;
            }
        }

        return [];
    }

    /**
     * The email this assertion identifies. The mapped attribute wins; the
     * NameID is the fallback, which is what an IdP configured with the
     * emailAddress NameID format and no attribute statement sends.
     */
    public function emailFor(string $attributeName): ?string
    {
        $candidates = [...$this->attributeValues($attributeName), $this->nameId];

        foreach ($candidates as $candidate) {
            $email = Str::lower(trim((string) $candidate));

            if ($email !== '' && filter_var($email, FILTER_VALIDATE_EMAIL) !== false) {
                return $email;
            }
        }

        return null;
    }

    /** @return list<string> */
    public function groups(string $attributeName): array
    {
        return array_values(array_filter(
            array_map(trim(...), $this->attributeValues($attributeName)),
            fn (string $value): bool => $value !== '',
        ));
    }
}
