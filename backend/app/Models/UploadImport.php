<?php

namespace App\Models;

use App\Models\Concerns\BelongsToOrganization;
use App\Models\Concerns\HasUlid;
use Illuminate\Database\Eloquent\Model;

class UploadImport extends Model
{
    use BelongsToOrganization;
    use HasUlid;

    protected $guarded = ['id'];

    protected function casts(): array
    {
        return ['columns' => 'array', 'row_count' => 'integer'];
    }

    public function toApiArray(): array
    {
        return [
            'ulid' => $this->ulid,
            'table' => $this->table_name,
            'fileName' => $this->file_name,
            'sheet' => $this->sheet_name,
            'mode' => $this->mode,
            'rowCount' => $this->row_count,
            'columns' => $this->columns,
            'createdAt' => $this->created_at->toIso8601String(),
        ];
    }
}
