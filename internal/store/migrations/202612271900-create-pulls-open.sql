-- The open pull requests are found without reading the JSON of all the others.
CREATE INDEX pulls_open ON pulls (updated_at) WHERE json_extract(pull, '$.state') = 'open';
