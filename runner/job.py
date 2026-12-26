"""Gives the rows to the code of somebody, and its table back.

Everything that comes from here after the code starts may be a lie of the code: box.go looks at it.
"""

import os
import resource
import sys

megabytes = int(sys.argv[1])
# When the memory of the machine ends, this goes first, and not the program that started it.
with open("/proc/self/oom_score_adj", "w") as score:
    score.write("1000")
# These are the hard limits, and we are nobody: no code takes them off.
for what, most in (
    (resource.RLIMIT_AS, megabytes << 20),
    (resource.RLIMIT_NPROC, 0),  # no other process, and no thread
    (resource.RLIMIT_FSIZE, 0),  # no file, and none in memory
    (resource.RLIMIT_NOFILE, 64),
    (resource.RLIMIT_CORE, 0),
    (resource.RLIMIT_MSGQUEUE, 0),
    (resource.RLIMIT_MEMLOCK, 0),
):
    resource.setrlimit(what, (most, most))

import datetime
import decimal
import inspect
import json
import math
import traceback

answer = os.fdopen(3, "w", encoding="utf-8", errors="replace", closefd=False)


def say(**line):
    answer.write(json.dumps(line, allow_nan=False))
    answer.write("\n")


class Shape(Exception):
    """What came back is not a table."""


def frame(columns, rows):
    made = {}
    for column in columns:
        name, kind = column["name"], column["type"].upper()
        values = [row.get(name) for row in rows]
        if kind in ("BIGINT", "INTEGER", "SMALLINT", "TINYINT"):
            made[name] = pandas.array([None if v is None else int(v) for v in values], dtype="Int64")
        elif kind in ("DOUBLE", "FLOAT", "REAL"):
            made[name] = pandas.array([math.nan if v is None else float(v) for v in values], dtype="float64")
        elif kind == "BOOLEAN":
            made[name] = pandas.array(values, dtype="boolean")
        elif kind.startswith("DECIMAL"):
            made[name] = pandas.Series([None if v is None else decimal.Decimal(str(v)) for v in values], dtype="object")
        elif kind == "DATE" or kind.startswith("TIMESTAMP"):
            made[name] = pandas.to_datetime(pandas.Series(values, dtype="object"), format="ISO8601")
        else:
            made[name] = pandas.Series(values, dtype="object")
    return pandas.DataFrame(made, columns=[column["name"] for column in columns])


def told(name, values, wanted):
    """The type of a column, and its values as JSON has them. What has to be exact is a text."""
    if wanted is not None:
        kind = str(wanted).upper()
        plain = {
            "BIGINT": int,
            "DOUBLE": float,
            "BOOLEAN": bool,
            "VARCHAR": str,
            "DATE": lambda v: pandas.Timestamp(v).date().isoformat(),
            "TIMESTAMP": lambda v: pandas.Timestamp(v).isoformat(sep=" "),
        }.get(kind)
        if plain is None:
            raise Shape(f"The column {name!r} cannot be {wanted!r}. Choose BIGINT, DOUBLE, BOOLEAN, VARCHAR, DATE or TIMESTAMP.")
        return kind, [None if v is None else plain(v) for v in values]
    kinds = {type(v) for v in values if v is not None}
    if not kinds or kinds == {str}:
        return "VARCHAR", values
    if kinds == {bool}:
        return "BOOLEAN", values
    if kinds == {int}:
        if all(v is None or -(2**63) <= v < 2**63 for v in values):
            return "BIGINT", values
        return "DECIMAL(38,0)", [None if v is None else str(v) for v in values]
    if kinds <= {int, float}:
        return "DOUBLE", [None if v is None else float(v) for v in values]
    if kinds <= {int, decimal.Decimal}:
        exact = [None if v is None else decimal.Decimal(v) for v in values]
        places = max((-v.as_tuple().exponent for v in exact if v is not None), default=0)
        places = min(max(places, 0), 18)
        return f"DECIMAL(38,{places})", [None if v is None else f"{v:.{places}f}" for v in exact]
    if kinds == {datetime.date}:
        return "DATE", [None if v is None else v.isoformat() for v in values]
    if kinds <= {datetime.datetime, pandas.Timestamp}:
        return "TIMESTAMP", [None if v is None else v.isoformat(sep=" ") for v in values]
    raise Shape(f"The column {name!r} has values that a table cannot have, or of more than one kind: {', '.join(sorted(k.__name__ for k in kinds))}.")


def plain(name, series):
    values = []
    for value in series:
        if isinstance(value, numpy.generic):
            value = value.item()
        if value is pandas.NA or value is pandas.NaT:
            value = None
        elif isinstance(value, decimal.Decimal) and not value.is_finite() or isinstance(value, float) and not math.isfinite(value):
            value = None  # a database has no such number
        values.append(value)
    return values


def table(made, types):
    if not isinstance(made, pandas.DataFrame):
        raise Shape(f"transform gave {type(made).__name__}, and not a DataFrame.")
    if not len(made.columns):
        raise Shape("The table has no columns.")
    names = [str(name) for name in made.columns]
    columns, values = [], []
    for at, name in enumerate(names):
        kind, read = told(name, plain(name, made.iloc[:, at]), types.get(name))
        columns.append({"name": name, "type": kind})
        values.append(read)
    say(columns=columns)
    for row in zip(*values):
        say(row=dict(zip(names, row)))
    answer.flush()


def line_of(error):
    if isinstance(error, SyntaxError) and error.filename == "<code>":
        return error.lineno or 0
    lines = [f.lineno for f in traceback.extract_tb(error.__traceback__) if f.filename == "<code>"]
    return lines[-1] if lines else 0


try:
    import numpy
    import pandas

    asked = json.loads(sys.stdin.readline())
    inputs = {}
    for one in asked.get("inputs") or []:
        rows = []
        while (line := sys.stdin.readline().strip()) != "null":
            if not line:
                raise EOFError("its rows did not arrive whole")
            rows.append(json.loads(line, parse_float=decimal.Decimal))
        inputs[one["name"]] = frame(one["columns"], rows)
        del rows
    space = {"__name__": "code", "pandas": pandas, "pd": pandas, "numpy": numpy, "np": numpy}
    exec(compile(asked["code"], "<code>", "exec"), space)
    work = space.get("transform")
    if not callable(work):
        raise Shape("The code has to define a function called transform.")
    wanted = list(inspect.signature(work).parameters)
    if missing := [name for name in wanted if name not in inputs]:
        raise Shape(f"transform asks for {', '.join(missing)}, and the tables are {', '.join(inputs) or 'none'}.")
    types = space.get("types") or {}
    table(work(**{name: inputs[name] for name in wanted}), types)
except MemoryError:
    inputs = rows = None
    say(failure={"code": "memory", "message": "The code needed more memory than it may use."})
except Shape as error:
    say(failure={"code": "shape", "message": str(error)})
except BaseException as error:
    say(failure={"code": "code", "message": f"{type(error).__name__}: {error}"[:2000], "line": line_of(error)})
answer.flush()
try:
    sys.stdout.flush()
except BaseException:
    pass  # the code may have put anything in its place
# Nothing that the code left behind runs at the end.
os._exit(0)
