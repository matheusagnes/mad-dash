<?php

/*
 * Writes what the validator answers to many values, for every rule the API uses, into
 * engine/Validator.validate.jsonl. Bodies pass through the same cleaning as a request.
 *
 *   php tests/Contract/validation.php <directory>
 */

use Illuminate\Container\Container;
use Illuminate\Foundation\Http\Middleware\ConvertEmptyStringsToNull;
use Illuminate\Foundation\Http\Middleware\TrimStrings;
use Illuminate\Http\Request;
use Illuminate\Support\Str;
use Illuminate\Translation\ArrayLoader;
use Illuminate\Translation\Translator;
use Illuminate\Validation\Factory;

require __DIR__.'/../../vendor/autoload.php';

$factory = new Factory(new Translator(new ArrayLoader, 'en'));
Container::setInstance(new Container);
$file = fopen(($argv[1] ?? exit("usage: validation.php <directory>\n")).'/engine/Validator.validate.jsonl', 'w');

$values = [
    '"text"', '""', '"  "', '" padded "', '"\u200b\ufeff x\u00a0"', '"0"', '"1"', '"007"', '"12"', '" 12 "', '"-3"', '"+3"', '"1.5"', '"1e3"', '".5"', '"5."',
    '"0x1A"', '"9223372036854775807"', '"9223372036854775808"', '"a@b"', '"a@b.co"', '"A.b+c@sub.example.com"', '"a..b@c.com"', '".a@c.com"', '"a@b_c.com"',
    '"a b@c.com"', '"\"a b\"@c.com"', '"a@-c.com"', '"a@c-.com"', '"á@ç.com"', '"a@b.com\n"', '"a@@b.com"', '"@b.com"', '"a@"', '"a"', '"a@[127.0.0.1]"', '"a@b.c0m"', '"ação"', '"true"',
    '0', '1', '2', '12', '-3', '1.0', '1.5', '12.0', '1e3', '1e25', 'true', 'false', 'null',
    '[]', '{}', '["a"]', '["a","b"]', '["a","a"]', '[1,"1"]', '[1,1.0,true]', '["editor"]', '[["editor"]]', '[""]', '[null]', '["  "]', '{"a":1}', '{"x":"y","b":2}', '{"0":"a","1":"b"}', '{"1":"a"}', '["a","b","c","d"]',
];
$rules = [
    'required', 'present', 'required|string|max:3', 'required|email', 'email|max:5', 'sometimes|string|max:8', 'nullable|string|min:2', 'sometimes|nullable|string|max:3',
    'required|boolean', 'integer', 'required|integer|min:2', 'nullable|integer|between:1,12', 'numeric', 'numeric|max:1.5', 'string|size:1', 'array', 'required|array|min:2', 'array|max:1',
    'array:a,b', 'list', 'required|in:admin,editor,1', 'array|in:a,editor', 'required|in:12,1.5', 'bail|string|min:30|max:1', 'integer|size:12', 'string|between:1,2', 'present|array|max:2', 'required|list',
];
$nested = [
    [['f' => 'present|array|max:3', 'f.*' => 'required|string|size:1|distinct']],
    [['f' => 'array', 'f.*' => 'distinct:strict']],
    [['f' => 'required|array', 'f.a' => 'required|integer']],
    [['f' => 'array', 'f.*' => 'integer']],
    [['f.x' => 'required_without:f.a|string', 'f.a' => 'integer']],
    [['f' => 'string', 'g' => 'required_without:f']],
];
$cases = [];
foreach ([...array_map(fn ($r) => ['f' => $r], $rules), ...array_map(fn ($n) => $n[0], $nested)] as $set) {
    foreach ([...array_map(fn ($v) => '{"f":'.$v.'}', $values), '{}', '[]', '{"g":1}', '{"f":{"a":"1","z":[1]},"g":""}'] as $body) {
        $cases[] = [$body, $set];
    }
}
foreach (['{"l":[{"a":1},{"b":"x"},{"a":null,"b":null},{}]}', '{"l":{"k":{"b":"x"}}}', '{"l":[1,"a",null]}'] as $body) {
    $cases[] = [$body, ['l' => 'required|array', 'l.*.a' => 'required_without:l.*.b|integer', 'l.*.b' => 'nullable|string']];
    $cases[] = [$body, ['l.*' => 'array:a,b', 'l.*.a' => 'sometimes|integer|distinct']];
}

foreach ($cases as [$body, $set]) {
    $request = Request::create('/', 'POST', server: ['CONTENT_TYPE' => 'application/json'], content: $body);
    (new TrimStrings)->handle($request, fn ($request) => (new ConvertEmptyStringsToNull)->handle($request, fn ($request) => $request));
    $validator = $factory->make($request->all(), $set);
    $answer = $validator->fails()
        ? ['failed' => array_map(fn (array $rules) => array_map(
            fn (string $rule, array $parameters) => Str::snake($rule).($parameters === [] ? '' : ':'.implode(',', $parameters)),
            array_keys($rules), $rules,
        ), $validator->failed())]
        : ['valid' => $validator->validated()];

    fwrite($file, json_encode(['in' => ['body' => $body, 'rules' => $set], 'out' => $answer],
        JSON_UNESCAPED_UNICODE | JSON_UNESCAPED_SLASHES | JSON_PRESERVE_ZERO_FRACTION | JSON_THROW_ON_ERROR)."\n");
}
