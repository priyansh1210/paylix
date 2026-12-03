package com.paylix.data.api

import android.content.Context
import com.paylix.data.db.TokenStore
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.logging.HttpLoggingInterceptor
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object ApiModule {

    // For a real device on the same Wi-Fi as your dev machine, replace <YOUR_PC_IP>
    // with your machine's local IP (e.g. 192.168.1.42).
    // Find it with: ipconfig (Windows) or ip addr (Linux/Mac)
    // Emulator:    http://10.0.2.2:8080/api/v1/
    // Real device: http://<YOUR_PC_IP>:8080/api/v1/
    // Production:  https://api.paylix.app/api/v1/
    private const val BASE_URL = "http://192.168.1.9:8080/api/v1/"

    @Provides
    @Singleton
    fun provideJson(): Json = Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
        // Without this, fields equal to their declared default (e.g. RegisterRequest.platform = "android")
        // are stripped from the JSON, so the backend's `required` validators reject them.
        encodeDefaults = true
    }

    @Provides
    @Singleton
    fun provideOkHttpClient(
        @ApplicationContext context: Context,
        tokenStore: TokenStore
    ): OkHttpClient = OkHttpClient.Builder()
        .addInterceptor { chain ->
            val token = tokenStore.getToken()
            val req = if (token != null) {
                chain.request().newBuilder()
                    .addHeader("Authorization", "Bearer $token")
                    .build()
            } else chain.request()
            chain.proceed(req)
        }
        .addInterceptor(HttpLoggingInterceptor().apply {
            level = HttpLoggingInterceptor.Level.BODY
        })
        .build()

    @Provides
    @Singleton
    fun provideRetrofit(client: OkHttpClient, json: Json): Retrofit = Retrofit.Builder()
        .baseUrl(BASE_URL)
        .client(client)
        .addConverterFactory(json.asConverterFactory("application/json".toMediaType()))
        .build()

    @Provides
    @Singleton
    fun providePaylixApi(retrofit: Retrofit): PaylixApi = retrofit.create(PaylixApi::class.java)
}
