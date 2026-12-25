<?php

namespace Tests\Support;

use RuntimeException;

/** An argument with no faithful JSON form (a closure, a connection): the call is not recorded. */
final class UnencodableValue extends RuntimeException {}
