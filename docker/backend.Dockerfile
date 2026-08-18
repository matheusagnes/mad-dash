FROM php:8.4-fpm-alpine

# openssh-client + sshpass: required by the SSH tunnel transport (proc_open of the ssh binary).
RUN apk add --no-cache openssh-client sshpass icu-dev libzip-dev postgresql-dev oniguruma-dev \
    && docker-php-ext-install pdo_mysql pdo_pgsql intl zip bcmath opcache

COPY --from=composer:2 /usr/bin/composer /usr/bin/composer

WORKDIR /var/www/html
COPY backend/ .
RUN composer install --no-dev --optimize-autoloader --no-interaction

EXPOSE 9000
CMD ["php-fpm"]
