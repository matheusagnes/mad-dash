<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use Illuminate\Database\Eloquent\Model;

class DataSourceRowRule extends Model
{
    use BelongsToOrganization;

    protected $fillable = ['data_source_id', 'schema_name', 'table_name', 'mode', 'column_name'];
}
